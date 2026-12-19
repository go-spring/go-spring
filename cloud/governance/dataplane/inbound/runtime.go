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

package inbound

import (
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	"go-spring.org/cloud/governance/dataplane/inbound/fault"
	"go-spring.org/cloud/governance/dataplane/inbound/observe"
	"go-spring.org/cloud/traffic"
)

// Runtime is the process's INBOUND data-plane composition root: the one object
// a server starter injects to reach every authority a request entering the
// process needs. Its outbound counterpart is
// [go-spring.org/cloud/governance/dataplane/outbound.Runtime]; the two share
// nothing but the traffic propagator, so an app that only calls never builds
// this one's dependencies and an app that only serves never builds that one's.
//
// It holds DATA-PLANE authorities only: the inbound admission manager, inbound
// fault injection and the inbound metric sink. The control plane is deliberately
// absent: policy and fault are two peer config roots, each with its own center,
// and they push into these same manager instances without the runtime knowing
// either of them. That keeps the control plane out of the request path's object
// graph and leaves the runtime a pure stack of layers.
//
// Its exported fields are the dependencies, declared rather than passed: the
// container injects them through the autowire tags, and a hand-built runtime
// (an embedder, a test) sets the same fields in a literal. Every one of them is
// a bean registered by the package that owns it.
//
// It is immutable after wiring, so it is safe for concurrent use.
type Runtime struct {
	// ServerFault is the INBOUND fault authority. Required, registered by its
	// own starter.
	ServerFault *fault.Manager `autowire:""`

	// Admission is the INBOUND admission authority: the manager that creates one
	// [admission.Guard] per server instance and pushes each the server policy.
	// Required, registered by the admission package. It is built over the
	// process's cluster limiter when a rate-limit backend contributes one.
	Admission *admission.Manager `autowire:""`

	// Traffic is the process traffic convention handed to every server
	// adapter. Required: the traffic package registers a default when the
	// application contributes none.
	Traffic traffic.Propagator `autowire:""`

	// ServerMetrics receives the inbound request's metric events; spans and the
	// access log are standard and are emitted by the observer itself. The
	// container injects this package's default bean; nil disables the inbound
	// metrics for a hand-built runtime.
	ServerMetrics observe.Metrics `autowire:""`
}

// The authorities above are the Runtime's whole vocabulary: a starter reads the
// field it needs directly (r.Admission, r.ServerFault, ...) — the fields are
// the injection point, and a getter in front of them would be a second owner
// of the same access, not a guarantee. [Runtime.InboundFor] is the only
// method, because it is the only place that knows two authorities at once.

// InboundFor returns the pair of inbound objects one route's middleware drives,
// wired together: the observer records the request plane, while the admission
// publishes its own state. It is the composition root's half of the inbound
// seam — the only place that knows both authorities — so no middleware wires
// the observe object to the admission itself. The handle, and the layer order
// it fixes, live in [Over].
func (r *Runtime) InboundFor(system, label string) (*Inbound, error) {
	return Over(system, label, r.Admission, r.ServerMetrics, r.ServerFault)
}
