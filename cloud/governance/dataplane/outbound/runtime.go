/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package outbound

import (
	"context"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/observe"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/mesh"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/errutil"
)

// Runtime is the process's OUTBOUND data-plane composition root: the one
// object a client starter injects to reach every authority a call leaving the
// process needs. Its inbound counterpart is
// [go-spring.org/cloud/governance/dataplane/inbound.Runtime]; the two share
// nothing but the traffic propagator, so an app that only serves never builds
// this one's dependencies and an app that only calls never builds that one's.
//
// It holds DATA-PLANE authorities only: the outbound resilience manager, the
// endpoint-selection manager, outbound fault injection and the in-process
// discovery directory. The control plane is deliberately absent: policy and
// fault are two peer config roots, each with its own center, and they push
// into these same manager instances without the runtime knowing either of
// them. That keeps the control plane out of the request path's object graph
// and leaves the runtime a pure stack of layers.
//
// Its exported fields are the dependencies, declared rather than passed: the
// container injects them through the autowire tags, and a hand-built runtime
// (an embedder, a test) sets the same fields in a literal. Every one of them is
// a bean registered by the package that owns it.
//
// It is immutable after wiring, so it is safe for concurrent use.
type Runtime struct {
	// Resilience is the OUTBOUND resilience authority the center drives and
	// [Runtime.ExecutorFor] builds on. Required.
	Resilience *resilience.Manager `autowire:""`

	// LoadBalance is the endpoint-selection authority. Required.
	LoadBalance *loadbalance.Manager `autowire:""`

	// ClientFault is the OUTBOUND fault authority, registered by its own
	// starter. Required, like the authorities above.
	ClientFault *fault.Manager `autowire:""`

	// Directory is the in-process discovery directory, registered by the
	// discovery package over every backend bean — an app with no backend gets an
	// empty directory, not a nil one. Required.
	Directory *discovery.Manager `autowire:""`

	// Traffic is the process traffic convention handed to every client
	// adapter. Required: the traffic package registers a default when the
	// application contributes none.
	Traffic traffic.Propagator `autowire:""`

	// PoolObserver is where pooled clients declare their snapshot source
	// on — the seam a pool-reporting system plugs into. Autowired from the
	// process's [connpool.Observer] bean (the OTel default, replaceable
	// by contributing another bean), because pool reporting is a process-wide
	// facility with no per-instance variance: the bean IS the customization
	// seam, and the default bean keeps the field never-nil under the
	// container; a hand-built runtime supplies its own.
	PoolObserver connpool.Observer `autowire:""`

	// ClientMetrics receives the outbound call's metric events; spans and the
	// access log are standard and are emitted by the executor wrapper itself.
	// The container injects the observe package's default bean; nil disables
	// the outbound metrics for a hand-built runtime.
	ClientMetrics observe.Metrics `autowire:""`
}

// The authorities above are the Runtime's whole vocabulary: a starter reads the
// field it needs directly (r.Resilience, r.LoadBalance, ...) — the fields are
// the injection point, and a getter in front of them would be a second owner
// of the same access, not a guarantee. The three composition helpers below
// are the only methods, because they are the only places that know two
// authorities at once.

// UsesDiscovery reports whether a client entry configured with serviceName should
// run in-process service discovery. It is the ONE place a client asks that
// question, and the ONE place mesh mode is consulted.
//
// Mesh wins: when the process runs behind a sidecar, the sidecar owns service
// discovery AND load balancing, so the client must dial its configured stable
// address (a service DNS name or a fixed endpoint) and leave selection to the
// sidecar. A configured service-name is then simply ignored — it is a harmless
// leftover of a config shared with non-mesh deployments, not an error. Running
// in-process discovery on top of the sidecar would balance twice and put the
// two layers' outlier decisions in conflict. The in-process breaker is not the
// same mistake: with no picker below it, the client's downstream unit is the
// sidecar's address, and the breaker legitimately owns THAT unit's health.
//
// The decision is a process-level fact: [mesh.Enabled] is a pure function of
// the process environment, so there is nothing to resolve or cache — this is
// simply the one place it is consulted, and it is consulted at construction
// time, not per request.
func (r *Runtime) UsesDiscovery(serviceName string) bool {
	return serviceName != "" && !mesh.Enabled()
}

// DiscoveryChain is the discovery-routed half of a client's endpoint selection:
// it resolves the discovery backend backendLabel names, binds it to service
// (narrowed by scheme), and registers the governed [loadbalance.Chain] under
// service — the whole "backend → resolver → chain" sequence every
// discovery-routed client constructor runs, in one call on the object that
// already owns both halves. Freshness lives inside the backend, so the resolver
// owns no resources; the chain registers under the same label that drives the
// client's protection executor, so its dialer picks under the selection in
// force from the first dial and is rebuilt when a rule moves it.
//
// It fails at construction when the label names no backend (an entry routed by
// service-name that cites none is a misconfiguration the operator must see at
// boot) or when the service cannot be resolved. system names the client family
// ("redis", "mysql", ...) and rides the error text only.
//
// The static counterpart is [loadbalance.NewStaticPool]: a fixed-address client
// builds a pool over its own configuration and no document reaches it — the
// caller chooses the arm with [Runtime.UsesDiscovery].
func (r *Runtime) DiscoveryChain(ctx context.Context, system, backendLabel, service, scheme string) (*loadbalance.Chain, error) {
	resolver, err := r.DiscoveryResolver(ctx, system, backendLabel, service, scheme)
	if err != nil {
		return nil, err
	}
	return r.LoadBalance.Chain(resolver, service)
}

// DiscoveryResolver is the first half of [Runtime.DiscoveryChain] for a client
// that only seeds an address list from the naming service and routes by its
// own means (a driver with cluster routing): the by-name resolver, and no
// chain registered under the service. system rides the error text only.
func (r *Runtime) DiscoveryResolver(ctx context.Context, system, backendLabel, service, scheme string) (discovery.Resolver, error) {
	backend, _ := r.Directory.Get(backendLabel)
	if backend == nil {
		if backendLabel == "" {
			return nil, errutil.Explain(nil,
				"%s: instance routes by service-name but sets no discovery backend (set its ${discovery} to the name of a discovery backend bean)", system)
		}
		return nil, errutil.Explain(nil,
			"%s: instance routes by service-name but cites discovery backend %q, which names no bean", system, backendLabel)
	}
	resolver, err := discovery.NewResolver(ctx, backend, service, scheme)
	if err != nil {
		return nil, errutil.Explain(err, "%s: discovery resolve %q failed", system, service)
	}
	return resolver, nil
}

// ExecutorFor returns the executor a client of the given system, labelled
// service, runs its calls on. It is the ONE place the outbound layers are
// composed — the runtime names observability, addressing and fault, the
// resilience authority names neither of the others, so the packages stay
// independent and this composition is all that ties them. It is the composition
// a client's constructor needs in one call, so no driver repeats it, on the one
// object a client already injects.
//
// Each layer holds its own next and delegates through [chain.Next], so the
// stack is written in the order it runs:
//
//	loadbalance  in the retry loop — picks the peer each round runs against,
//	             excluding the peers this call already failed against; the
//	             round's outcome settles the peer here, exactly once
//	fault        innermost — next is nil, so it fires just after the pick,
//	             just before fn: an injected error is not peer evidence
//	resilience   middle    — its retry loop calls the layers below per attempt
//	observe      outermost — the span covers every attempt, gate and fire
//
// picker is the client's endpoint selection: a governed [loadbalance.Chain]
// for a discovery-routed client, a [loadbalance.Pool] built by
// [loadbalance.NewStaticPool] for a fixed-address one, or nil for a client with
// a single fixed target — a mesh sidecar, a driver that routes by itself —
// whose rounds then all run against a fixed peer. Dynamic and static addressing
// are the same seam here: the executor picks, excludes and settles a peer the
// same way either way (see [loadbalance.Picker]). A nil picker is the
// historical three-layer stack.
//
// Fault's next is nil because it is the last layer: it wraps the fn it hands
// down, and [chain.Next] calls that fn directly. Placing it BEFORE resilience
// would put the fire outside the retry loop and the breaker, which is exactly
// what a fire must flow through to validate the stack. The two planes stay
// separate: the observer records the request, while the resilience executor
// publishes its own breaker and budget state from its own package.
//
// "system" is the client's backend name ("mysql", "redigo", ...), which
// clients also declare in their operations; it is a parameter rather than state
// because one runtime serves every kind of client.
// def is the label's static timeout/retry baseline the client hands the
// governance channel at construction: the policy a call runs under when the
// pushed document names no rule for the label (a pushed rule always wins).
// The zero value declares no baseline. See [resilience.Manager.Wrap].
//
// opts adjusts the observe layer this method adds on top. The default is the
// full layer: its own span, the metrics and the access log. [WithTransportSpan]
// composes only the metrics and access log, for a client whose transport
// already opens the call span (otelhttp), so the call keeps one span.
//
// The breaker sits ABOVE the picker on purpose: it answers whether the unit is
// still worth attempting, and it samples the logical call (all retries), not an
// endpoint's attempt. Instance-level trouble is the addressing layer's to act
// on — a retry excludes the failed address and re-picks, and outlier suspension
// takes a bad endpoint out of rotation — so one bad endpoint does not become
// the unit's failure rate. When that rate does rise, the unit really is failing.
func (r *Runtime) ExecutorFor(system, label string, picker loadbalance.Picker, def resilience.TimeoutRetry, opts ...ExecutorOption) chain.Executor {
	var o executorOptions
	for _, opt := range opts {
		opt(&o)
	}
	var exec chain.Executor = r.ClientFault.WrapClientExecutor(nil)
	if picker != nil {
		exec = loadbalance.Wrap(picker, exec)
	}
	exec = r.Resilience.Wrap(label, exec, def)
	if o.transportSpan {
		return observe.WrapClientSignals(exec, system, label, r.ClientMetrics)
	}
	return observe.WrapClientExecutor(exec, system, label, r.ClientMetrics)
}

// ExecutorOption customizes the composition [Runtime.ExecutorFor] performs.
type ExecutorOption func(*executorOptions)

type executorOptions struct {
	transportSpan bool
}

// WithTransportSpan tells [Runtime.ExecutorFor] that the client's transport
// already opens the per-call span (an otelhttp RoundTripper), so the observe
// layer emits the metrics and access log without opening a second span.
func WithTransportSpan() ExecutorOption {
	return func(o *executorOptions) { o.transportSpan = true }
}
