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

package StarterDiscoveryConsul

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/consul/api"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/controlplane/registration"
	"go-spring.org/log"
	StarterConsul "go-spring.org/starter-consul"
	"go-spring.org/stdlib/errutil"
)

// consulRegistry publishes instances to a Consul agent and keeps each one live
// by passing its TTL health check on a background heartbeat until Deregister.
type consulRegistry struct {
	client                  *StarterConsul.Client
	ttl                     time.Duration
	deregisterCriticalAfter time.Duration

	mu         sync.Mutex
	heartbeats map[string]chan struct{}      // service ID -> heartbeat stop channel
	regs       map[string]discovery.Instance // service ID -> last registered value

	// obs is the block's observability layer; it carries the identity (system,
	// center) every reported attempt and log line is labelled with.
	obs registration.Observer
}

// newConsulRegistry returns a registry writing through client (the shared
// center client; the agent was already probed when client was built) with c's
// TTL and auto-deregistration window. It does NOT close client — the owner
// (consulCenter, or the standalone fallback in starter.go) does.
func newConsulRegistry(c ConsulConfig, client *StarterConsul.Client, obs registration.Observer) (*consulRegistry, error) {
	if client == nil {
		return nil, errutil.Explain(nil, "discovery-consul: nil consul client")
	}
	// A non-positive TTL would make the heartbeat's ticker panic, so reject it
	// at construction where the misconfiguration is still attributable.
	if c.TTL <= 0 {
		return nil, errutil.Explain(nil, "discovery-consul: ttl must be positive, got %s", c.TTL)
	}
	return &consulRegistry{
		client:                  client,
		ttl:                     c.TTL,
		deregisterCriticalAfter: c.DeregisterCriticalAfter,
		heartbeats:              map[string]chan struct{}{},
		regs:                    map[string]discovery.Instance{},
		obs:                     obs,
	}, nil
}

// serviceID returns the Consul service instance id: the caller-supplied ID, or a
// stable one derived from the service name and advertised address.
// Consul's own metadata keys: the catalog has no dedicated fields for these
// attributes, so [Instance.Version], [Instance.Zone] and [Instance.Scheme]
// ride the meta map under these keys.
const (
	metaKeyVersion = "version"
	metaKeyZone    = "zone"
	metaKeyScheme  = "scheme"
)

// registrationMeta folds the instance's routing dimensions (version, zone,
// scheme) into the meta map Consul stores: the catalog has no dedicated fields
// for them, and the discovery read side restores them from these keys.
func registrationMeta(reg discovery.Instance) map[string]string {
	if reg.Version == "" && reg.Zone == "" && reg.Scheme == "" {
		return reg.Metadata
	}
	md := make(map[string]string, len(reg.Metadata)+3)
	for k, v := range reg.Metadata {
		md[k] = v
	}
	if reg.Version != "" {
		md[metaKeyVersion] = reg.Version
	}
	if reg.Zone != "" {
		md[metaKeyZone] = reg.Zone
	}
	if reg.Scheme != "" {
		md[metaKeyScheme] = reg.Scheme
	}
	return md
}

func serviceID(reg discovery.Instance) string {
	if reg.ID != "" {
		return reg.ID
	}
	return reg.ServiceName + "-" + reg.Addr
}

// normalizeWeight clamps a misconfigured negative weight to 1 at write time.
// 0 passes through as the drain signal; an unset weight is expressed by the
// ${spring.registration.weight} default, not by this clamp. Register and
// UpdateWeight share it so both write paths agree on the contract.
func normalizeWeight(w int) int {
	if w < 0 {
		return 1
	}
	return w
}

// Register publishes reg with a TTL health check, passes the check immediately
// so the instance is healthy without waiting a full TTL, then keeps it passing
// on a background heartbeat until Deregister.
func (r *consulRegistry) Register(ctx context.Context, reg discovery.Instance) error {
	reg.Weight = normalizeWeight(reg.Weight)
	if _, _, err := net.SplitHostPort(reg.Addr); err != nil {
		return errutil.Explain(err, "discovery-consul: addr %q must be host:port", reg.Addr)
	}
	if _, err := strconv.Atoi(reg.Addr[strings.LastIndex(reg.Addr, ":")+1:]); err != nil {
		return errutil.Explain(err, "discovery-consul: addr %q has a non-numeric port", reg.Addr)
	}
	id := serviceID(reg)
	checkID := "service:" + id
	if err := registration.RegisterAttempt(ctx, r.obs, reg.ServiceName, registration.ReasonInitial, func(actx context.Context) error {
		return r.upsert(actx, reg)
	}); err != nil {
		return errutil.Explain(err, "discovery-consul: register %q", reg.ServiceName)
	}
	// The first TTL pass is best-effort: the heartbeat below retries it every
	// half TTL, so a failure here only delays "passing", it never fails Register.
	if err := r.client.UpdateTTL(ctx, checkID, "", api.HealthPassing); err != nil {
		log.Warn(ctx, starterTag, "consul initial TTL pass failed (the heartbeat below retries it)", append(
			[]log.Field{
				log.String("system", r.obs.System()),
				log.String("center", r.obs.Center()),
				log.String("service", reg.ServiceName),
				log.String("operation", "register"),
				log.String("reason", registration.ReasonInitial),
				log.String("status", registration.StatusOf(err)),
				log.Err(err),
			},
			log.String("check_id", checkID),
		)...)
	}

	stop := make(chan struct{})
	r.mu.Lock()
	// Re-registering the same instance refreshes it: retire the old heartbeat.
	if old, ok := r.heartbeats[id]; ok {
		close(old)
	}
	r.heartbeats[id] = stop
	r.regs[id] = reg
	r.mu.Unlock()

	go r.heartbeat(id, reg.ServiceName, stop)
	return nil
}

// reRegister re-runs the (idempotent) service upsert for id. It is the
// self-healing escalation of the heartbeat: if Consul dropped the service —
// the check went critical past DeregisterCriticalServiceAfter, or the local
// agent restarted and lost it — UpdateTTL alone can never recover (the check
// is gone), while ServiceRegister recreates service and check, after which the
// regular TTL passes keep it alive again.
func (r *consulRegistry) reRegister(ctx context.Context, id string) error {
	r.mu.Lock()
	reg, ok := r.regs[id]
	r.mu.Unlock()
	if !ok {
		return nil
	}
	// The attempt derives from the heartbeat's context, so its line inherits the
	// instance's fields and joins the attempt's own span: the retry being
	// reported and the span recording it are one event in the trace, not two
	// unconnected ones.
	return registration.RegisterAttempt(ctx, r.obs, reg.ServiceName, registration.ReasonSelfHeal, func(actx context.Context) error {
		err := r.upsert(actx, reg)
		if err != nil {
			log.Error(actx, starterTag, err, "consul re-register failed; the heartbeat retries it",
				log.String("system", r.obs.System()),
				log.String("center", r.obs.Center()),
				log.String("service", reg.ServiceName),
				log.String("operation", "register"),
				log.String("reason", registration.ReasonSelfHeal),
				log.String("id", id),
				log.String("status", registration.StatusOf(err)))
		}
		return err
	})
}

// upsert writes reg's full service-and-check registration, weight included. It
// is the single write step shared by Register, the heartbeat's self-healing
// re-register, and UpdateWeight, so all three advertise the identical entry
// apart from the weight.
func (r *consulRegistry) upsert(ctx context.Context, reg discovery.Instance) error {
	return r.client.ServiceRegister(ctx, r.buildRegistration(reg))
}

// buildRegistration assembles the full Consul service registration for reg —
// the TTL check definition included — so Register and UpdateWeight both
// upsert the identical entry apart from the weight.
func (r *consulRegistry) buildRegistration(reg discovery.Instance) *api.AgentServiceRegistration {
	host, portStr, err := net.SplitHostPort(reg.Addr)
	if err != nil {
		host = reg.Addr
	}
	port, _ := strconv.Atoi(portStr)
	return &api.AgentServiceRegistration{
		ID:      serviceID(reg),
		Name:    reg.ServiceName,
		Address: host,
		Port:    port,
		// Consul has no dedicated fields for the routing dimensions, so they
		// ride in the meta map under the reserved keys; the discovery read
		// side restores them from there.
		Meta: registrationMeta(reg),
		// Consul treats a passing weight of 0 as "no traffic", which is exactly
		// the drain signal; a positive weight is advertised as-is.
		Weights: &api.AgentWeights{Passing: reg.Weight, Warning: 1},
		Check: &api.AgentServiceCheck{
			CheckID:                        "service:" + serviceID(reg),
			TTL:                            r.ttl.String(),
			DeregisterCriticalServiceAfter: r.deregisterCriticalAfter.String(),
		},
	}
}

// UpdateWeight re-publishes reg's entry with a new weight. ServiceRegister is
// an upsert on the service ID, so the same TTL check (kept passing by the
// existing heartbeat goroutine) survives and subscribers see the new weight
// without any re-registration. A weight of 0 drains the instance — Consul
// routes no traffic to a zero-weight service. It fails if reg was never
// registered through Register.
func (r *consulRegistry) UpdateWeight(ctx context.Context, reg discovery.Instance, weight int) error {
	id := serviceID(reg)
	r.mu.Lock()
	last, ok := r.regs[id]
	r.mu.Unlock()
	if !ok {
		return errutil.Explain(nil, "discovery-consul: update weight for unregistered instance %q", id)
	}
	last.Weight = normalizeWeight(weight)
	if err := registration.WeightChange(ctx, r.obs, last.ServiceName, func(actx context.Context) error {
		return r.upsert(actx, last)
	}); err != nil {
		return errutil.Explain(err, "discovery-consul: update weight %q", last.ServiceName)
	}
	r.mu.Lock()
	r.regs[id] = last
	r.mu.Unlock()
	return nil
}

// heartbeat re-passes the TTL check of service id at half the TTL until stop
// is closed. A failed pass can never be "just dropped": failures are logged
// (escalating to Error once they persist), and once they do persist the
// service is re-registered — an idempotent upsert — because if the outage
// outlasted DeregisterCriticalServiceAfter (or the agent restarted), the
// check no longer exists and only a re-register brings the instance back.
// service is carried only to identify the log lines: the heartbeat's failures
// are the per-instance signal an operator alerts on, and the service name is
// what joins them to the registration metrics for the same instance.
func (r *consulRegistry) heartbeat(id, service string, stop <-chan struct{}) {
	ctx := context.Background()
	checkID := "service:" + id
	interval := r.ttl / 2
	if interval <= 0 {
		interval = r.ttl
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	const persistAfter = 3
	var failures int
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			err := r.client.UpdateTTL(ctx, checkID, "", api.HealthPassing)
			if err == nil {
				failures = 0
				continue
			}
			failures++
			if failures >= persistAfter {
				log.Error(ctx, starterTag, err, "consul TTL heartbeat failed repeatedly; re-registering the service to recover",
					log.String("system", r.obs.System()),
					log.String("center", r.obs.Center()),
					log.String("service", service),
					log.String("operation", "register"),
					log.String("reason", registration.ReasonSelfHeal),
					log.String("check_id", checkID),
					log.Int("failures", failures))
				// Re-register (upsert) instead of only logging: recreates the
				// service and check if Consul already dropped them. The attempt
				// reports its own outcome against its span.
				_ = r.reRegister(ctx, id)
			} else {
				log.Warn(ctx, starterTag, "consul TTL heartbeat failed",
					log.String("system", r.obs.System()),
					log.String("center", r.obs.Center()),
					log.String("service", service),
					log.String("operation", "register"),
					log.String("reason", registration.ReasonSelfHeal),
					log.String("status", registration.StatusOf(err)),
					log.String("check_id", checkID),
					log.Int("failures", failures),
					log.Err(err))
			}
		}
	}
}

// Deregister stops the heartbeat and removes the instance. It is idempotent:
// deregistering an instance that is not registered is a no-op that still asks
// Consul to drop the id, and Consul answering 404 for an id it does not hold is
// that no-op — the discovery core calls Deregister from both PreStop and the
// Stop fallback, so a repeat call is the normal shutdown path, not a failure.
func (r *consulRegistry) Deregister(ctx context.Context, reg discovery.Instance) error {
	id := serviceID(reg)
	r.mu.Lock()
	if stop, ok := r.heartbeats[id]; ok {
		close(stop)
		delete(r.heartbeats, id)
	}
	delete(r.regs, id)
	r.mu.Unlock()
	if err := registration.DeregisterAttempt(ctx, r.obs, reg.ServiceName, func(context.Context) error {
		err := r.client.ServiceDeregister(ctx, id)
		var statusErr api.StatusError
		if errors.As(err, &statusErr) && statusErr.Code == http.StatusNotFound {
			err = nil // already gone: the desired end state holds
		}
		return err
	}); err != nil {
		return errutil.Explain(err, "discovery-consul: deregister %q", reg.ServiceName)
	}
	return nil
}
