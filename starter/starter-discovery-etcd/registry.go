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

package StarterDiscoveryEtcd

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/controlplane/registration"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	clientv3 "go.etcd.io/etcd/client/v3"
)

// instanceValue is THIS backend's stored JSON payload; a discovery reader of
// the same prefix/path reconstructs an Endpoint from it. The near-identical
// struct in the zookeeper starter is deliberate duplication, not a shared
// contract: the wire format is a frozen compatibility surface owned by each
// backend's storage (old entries must keep decoding), so sharing one type
// would couple the two formats' evolution - a field added for one backend's
// needs would silently become part of the other's stored data.
type instanceValue struct {
	ServiceName string            `json:"service_name"`
	Addr        string            `json:"addr"`
	Weight      int               `json:"weight,omitempty"`
	Version     string            `json:"version,omitempty"`
	Zone        string            `json:"zone,omitempty"`
	Scheme      string            `json:"scheme,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

// etcdRegistry publishes instances to an etcd cluster. Each instance is written
// under a key bound to its own lease and kept alive by a background keep-alive;
// if the process dies the lease expires and etcd deletes the key automatically.
// If the keep-alive dies instead (etcd restart, lease expired server-side), the
// registry re-grants a lease and re-puts the key with exponential backoff, so
// the entry always comes back without operator action.
type etcdRegistry struct {
	ctx context.Context
	// client is the lease-protocol seam (client.go): the production value wraps
	// the backend's *clientv3.Client, tests inject an in-process double.
	client    registryKV
	keyPrefix string
	ttlSecs   int64

	// obs is the backend block's observability layer; it carries the identity
	// (system, center) every reported attempt and log line is labelled with.
	obs registration.Observer

	// backoffBase/backoffCap pace the re-register retry loop after a keep-alive
	// loss: 1s doubling up to 1min. Fields (not constants) so tests shrink them.
	backoffBase time.Duration
	backoffCap  time.Duration

	mu    sync.Mutex
	holds map[string]*hold // instance key -> its lease keep-alive
}

// hold tracks the lease and keep-alive goroutine backing one registered key,
// plus the last payload written under it so a weight update can rewrite the
// full instanceValue without rebuilding the lease — and so the self-healing
// loop can re-register the current value after a keep-alive loss.
type hold struct {
	leaseID clientv3.LeaseID
	cancel  context.CancelFunc
	reg     discovery.Instance

	// done is closed by stop to end the keep-alive drain and the re-register
	// retry loop; stopOnce makes stop idempotent (Deregister + re-Register).
	done     chan struct{}
	stopOnce sync.Once
}

// newHold builds a hold for reg with its stop signal wired up.
func newHold(reg discovery.Instance) *hold {
	return &hold{reg: reg, done: make(chan struct{})}
}

// stop cancels the keep-alive context and signals the watcher goroutine to
// exit. It is idempotent and safe to call from any goroutine; cancel may be
// nil if a concurrent publish has not stored it yet — publish also checks
// done after storing, so a stop racing publish still cancels the keep-alive.
func (h *hold) stop() {
	h.stopOnce.Do(func() {
		if h.cancel != nil {
			h.cancel()
		}
		close(h.done)
	})
}

// stopped reports whether stop has been called (Deregister or retirement).
func (h *hold) stopped() bool {
	select {
	case <-h.done:
		return true
	default:
		return false
	}
}

// stopHold stops h under the registry lock: hold fields (leaseID, cancel) are
// written by publish under the same lock, so a stop racing a re-publish never
// misses the cancel func.
func (r *etcdRegistry) stopHold(h *hold) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h.stop()
}

// newEtcdRegistry returns a registry writing through cli (the shared center
// client; the cluster was already probed when cli was built) with c's prefix
// and TTL. It does NOT close cli — the owner (etcdBackend) does.
func newEtcdRegistry(ctx context.Context, c EtcdConfig, cli registryKV, obs registration.Observer) (*etcdRegistry, error) {
	if cli == nil {
		return nil, errutil.Explain(nil, "discovery-etcd: nil etcd client")
	}
	return &etcdRegistry{
		ctx:         ctx,
		client:      cli,
		keyPrefix:   c.KeyPrefix,
		ttlSecs:     c.ttlSeconds(),
		backoffBase: time.Second,
		backoffCap:  time.Minute,
		obs:         obs,
		holds:       map[string]*hold{},
	}, nil
}

// instanceID returns the instance id within the service: the caller-supplied ID,
// or a stable one derived from the service name and advertised address.
func instanceID(reg discovery.Instance) string {
	if reg.ID != "" {
		return reg.ID
	}
	return reg.ServiceName + "-" + reg.Addr
}

// keyFor returns the etcd key an instance is written under: prefix + service +
// "/" + instance id.
func (r *etcdRegistry) keyFor(reg discovery.Instance) string {
	return r.keyPrefix + reg.ServiceName + "/" + instanceID(reg)
}

// revokeQuietly releases id on the way out of a path that has already failed,
// so a revoke error must never mask the failure being reported. Nothing renews
// a lease released here, so it expires within its TTL rather than leaking — but
// a key already written under it stays discoverable until then, which is a
// window the published gauge cannot show. The log is what makes it visible.
//
// The call is bounded (revokeTimeout): it runs on failure paths where the
// cluster is often the reason for the failure, and one caller (Register's
// supersede path) holds the registry lock — an unbounded revoke against a
// dead cluster would block Register, and every later operation, forever.
func (r *etcdRegistry) revokeQuietly(ctx context.Context, id clientv3.LeaseID, what string) {
	ctx, cancel := context.WithTimeout(ctx, revokeTimeout)
	defer cancel()
	if _, err := r.client.Revoke(ctx, id); err != nil {
		log.Warn(ctx, starterTag, "discovery-etcd revoke lease failed (it expires with its TTL)",
			log.String("after", what), log.Err(err))
	}
}

// revokeTimeout bounds one lease-revoke, on the failure paths (where the
// cluster is often the reason the path failed) and on Deregister (where the
// caller's shutdown ctx may carry no deadline at all); a dead cluster must not
// hold the caller open. The timeout nests under the caller's ctx when it has
// one.
const revokeTimeout = 5 * time.Second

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

// Register grants a lease, writes the instance under it, and starts a keep-alive
// so the entry stays live until Deregister or process death. A watcher goroutine
// drains keep-alive renewals and, if the keep-alive channel closes (etcd
// restart, lease lost), re-registers with backoff so the key never silently
// vanishes. Registering the same instance again refreshes it: the previous
// lease is revoked first.
func (r *etcdRegistry) Register(ctx context.Context, reg discovery.Instance) error {
	if err := errutil.RequireField("discovery-etcd", "addr", reg.Addr); err != nil {
		return err
	}
	reg.Weight = normalizeWeight(reg.Weight)

	h := newHold(reg)
	var ka <-chan *clientv3.LeaseKeepAliveResponse
	if err := registration.RegisterAttempt(ctx, r.obs, reg.ServiceName, registration.ReasonInitial, func(ctx context.Context) error {
		var err error
		ka, err = r.etcdPublish(ctx, h)
		return err
	}); err != nil {
		return err
	}

	key := r.keyFor(reg)
	r.mu.Lock()
	// Re-registering the same instance refreshes it: retire the old lease.
	// (Already under r.mu, so retire inline rather than via stopHold.)
	if old, ok := r.holds[key]; ok {
		old.stop()
		r.revokeQuietly(ctx, old.leaseID, "superseded "+key)
	}
	r.holds[key] = h
	r.mu.Unlock()

	go r.watchKeepAlive(key, h, ka)
	return nil
}

// etcdPublish grants a fresh lease, puts reg's key under it, and starts the
// keep-alive whose renewal channel the caller must drain. It stores the new
// lease and cancel func in h so UpdateWeight writes ride the current lease and
// stop cancels the live keep-alive. It is the single (re-)registration step
// used by both Register and the self-healing loop.
func (r *etcdRegistry) etcdPublish(ctx context.Context, h *hold) (<-chan *clientv3.LeaseKeepAliveResponse, error) {
	// Snapshot the payload under the lock: UpdateWeight may rewrite h.reg
	// concurrently, and a re-publish must carry the latest advertised weight.
	r.mu.Lock()
	reg := h.reg
	r.mu.Unlock()
	val, err := json.Marshal(instanceValue{
		ServiceName: reg.ServiceName,
		Addr:        reg.Addr,
		Weight:      reg.Weight,
		Version:     reg.Version,
		Zone:        reg.Zone,
		Scheme:      reg.Scheme,
		Metadata:    reg.Metadata,
	})
	if err != nil {
		return nil, errutil.Explain(err, "discovery-etcd: marshal instance %q", reg.ServiceName)
	}
	// The publish step runs detached from Register's ctx (the self-healing loop
	// calls it from its own goroutine), so bound each etcd call by the lease
	// TTL — a dead cluster fails this step rather than blocking forever. The
	// caller's ctx (the attempt's span ctx) is still the parent, so logs and
	// spans for one attempt stay one trace event.
	ctx, cancel := context.WithTimeout(ctx, time.Duration(r.ttlSecs)*time.Second)
	defer cancel()
	grant, err := r.client.Grant(ctx, r.ttlSecs)
	if err != nil {
		return nil, errutil.Explain(err, "discovery-etcd: grant lease for %q", reg.ServiceName)
	}
	key := r.keyFor(reg)
	if _, err := r.client.Put(ctx, key, string(val), grant.ID); err != nil {
		r.revokeQuietly(ctx, grant.ID, "failed put "+key)
		return nil, errutil.Explain(err, "discovery-etcd: put %q", key)
	}

	// KeepAlive runs until its context is cancelled (on stop). The returned
	// channel must be drained or the lease will not be renewed.
	kaCtx, kaCancel := context.WithCancel(r.ctx)
	ka, err := r.client.KeepAlive(kaCtx, grant.ID)
	if err != nil {
		kaCancel()
		r.revokeQuietly(ctx, grant.ID, "failed keepalive "+key)
		return nil, errutil.Explain(err, "discovery-etcd: keepalive for %q", reg.ServiceName)
	}

	r.mu.Lock()
	h.leaseID = grant.ID
	h.cancel = kaCancel
	r.mu.Unlock()
	// A stop that raced this publish (before cancel was stored) could not
	// cancel the keep-alive context; catch up so it never leaks.
	if h.stopped() {
		kaCancel()
	}
	return ka, nil
}

// watchKeepAlive drains keep-alive renewals for one hold. The channel closes
// when the keep-alive dies (etcd restart, lease expired server-side, or the
// local stop). Unless the hold was stopped on purpose (Deregister /
// re-Register), that means the registered key will vanish once the TTL
// elapses, so it re-runs the publish step with exponential backoff (base 1s
// doubling, capped at 1min) until the instance is registered again.
func (r *etcdRegistry) watchKeepAlive(key string, h *hold, ka <-chan *clientv3.LeaseKeepAliveResponse) {
	// This instance's identity rides on the context for the life of the
	// keep-alive drain: every line below carries it without repeating it. The
	// goroutine outlives any request, so the context is minted here, and each
	// re-registration attempt derives from it (see the attempt below), so the
	// attempt's span and the drain's lines carry one identity.
	ctx := log.RootFields(
		log.String("system", r.obs.System()),
		log.String("center", r.obs.Center()),
		log.String("service", h.reg.ServiceName),
		log.String("operation", "register"),
		log.String("reason", registration.ReasonSelfHeal),
	)
	for {
		// Drain renewals; the lease is kept alive as long as we consume them.
		// The channel closing is the keep-alive death signal.
		for range ka {
		}
		if h.stopped() {
			return
		}
		err := errutil.Explain(nil, "etcd keepalive died (unreachable or lease lost), key %s", key)
		log.Error(ctx, starterTag, err, "keepalive died (etcd unreachable or lease lost); re-registering with backoff",
			log.String("key", key))
		backoff := r.backoffBase
		for {
			if h.stopped() {
				return
			}
			// The attempt derives from the drain's context, so its lines inherit
			// the identity fields above and join the attempt's own span: the
			// failure being retried and the span recording it are one event in
			// the trace, not two unconnected ones.
			var nka <-chan *clientv3.LeaseKeepAliveResponse
			err := registration.RegisterAttempt(ctx, r.obs, h.reg.ServiceName, registration.ReasonSelfHeal, func(actx context.Context) error {
				var err error
				nka, err = r.etcdPublish(actx, h)
				if err != nil {
					log.Error(actx, starterTag, err, "re-register failed; retrying",
						log.String("status", registration.StatusOf(err)),
						log.String("key", key),
						log.String("backoff", backoff.String()))
					return err
				}
				log.Info(actx, starterTag, "re-registered under a new lease",
					log.String("key", key))
				return nil
			})
			if err == nil {
				ka = nka
				break
			}
			select {
			case <-h.done:
				return
			case <-time.After(backoff):
			}
			backoff *= 2
			if backoff > r.backoffCap {
				backoff = r.backoffCap
			}
		}
	}
}

// UpdateWeight rewrites reg's key with a new weight on its existing lease —
// no lease is granted, revoked or re-kept-alive, so the instance never
// disappears from discovery mid-update and watchers simply see a new value
// for the same key. It fails if reg was never registered through Register.
func (r *etcdRegistry) UpdateWeight(ctx context.Context, reg discovery.Instance, weight int) error {
	key := r.keyFor(reg)
	r.mu.Lock()
	h, ok := r.holds[key]
	var lease clientv3.LeaseID
	if ok {
		// Snapshot the lease under the same lock: a concurrent self-heal
		// re-publish rewrites h.leaseID, and reading it later unsynchronized
		// is a data race.
		lease = h.leaseID
	}
	r.mu.Unlock()
	if !ok {
		return errutil.Explain(nil, "discovery-etcd: update weight for unregistered instance %q", key)
	}
	updated := h.reg
	updated.Weight = normalizeWeight(weight)
	val, err := json.Marshal(instanceValue{
		ServiceName: updated.ServiceName,
		Addr:        updated.Addr,
		Weight:      updated.Weight,
		Version:     updated.Version,
		Zone:        updated.Zone,
		Scheme:      updated.Scheme,
		Metadata:    updated.Metadata,
	})
	if err != nil {
		return errutil.Explain(err, "discovery-etcd: marshal instance %q", updated.ServiceName)
	}
	// Reported around the write itself: a marshal failure above never reached
	// the center, so it is not a discovery-center operation outcome.
	if err := registration.WeightChange(ctx, r.obs, reg.ServiceName, func(ctx context.Context) error {
		_, err := r.client.Put(ctx, key, string(val), lease)
		return err
	}); err != nil {
		return errutil.Explain(err, "discovery-etcd: update weight put %q", key)
	}
	r.mu.Lock()
	h.reg = updated
	r.mu.Unlock()
	return nil
}

// Deregister stops the keep-alive and revokes the lease, which deletes the key.
// It is idempotent: deregistering an instance that is not registered is a no-op.
func (r *etcdRegistry) Deregister(ctx context.Context, reg discovery.Instance) error {
	key := r.keyFor(reg)
	r.mu.Lock()
	h, ok := r.holds[key]
	var lease clientv3.LeaseID
	if ok {
		delete(r.holds, key)
		// Snapshot the lease under the same lock (see UpdateWeight): a
		// concurrent self-heal re-publish rewrites h.leaseID.
		lease = h.leaseID
	}
	r.mu.Unlock()
	if !ok {
		return nil
	}
	r.stopHold(h)
	if err := registration.DeregisterAttempt(ctx, r.obs, reg.ServiceName, func(ctx context.Context) error {
		// Bound the revoke here: the caller's ctx may be the shutdown ctx, which
		// carries no deadline, and an unreachable cluster would otherwise keep
		// WaitForReady waiting until the process gives up. Same budget as the
		// failure-path revoke.
		ctx, cancel := context.WithTimeout(ctx, revokeTimeout)
		defer cancel()
		_, err := r.client.Revoke(ctx, lease)
		return err
	}); err != nil {
		return errutil.Explain(err, "discovery-etcd: revoke lease for %q", reg.ServiceName)
	}
	return nil
}
