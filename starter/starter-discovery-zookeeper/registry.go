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

package StarterDiscoveryZookeeper

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/go-zookeeper/zk"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/controlplane/registration"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// instanceValue is THIS backend's stored JSON payload; a discovery reader of
// the same prefix/path reconstructs an Endpoint from it. The near-identical
// struct in the etcd starter is deliberate duplication, not a shared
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

// zkRegistry publishes instances to a ZooKeeper ensemble as ephemeral znodes.
// An ephemeral node lives only as long as the client session, so ZooKeeper
// removes it automatically when the process dies without Deregister. The
// mirror side of that contract: when the session dies but the process lives
// (ensemble restart, network partition longer than the session timeout), the
// nodes vanish too — so a monitor goroutine watches the session state and
// re-creates every registered node once the session is re-established, with
// exponential backoff. Session changes arrive on the event channel returned by
// zk.Connect; the events are only wake-up signals, the state itself is always
// read through Conn.State.
type zkRegistry struct {
	conn     *zk.Conn
	events   <-chan zk.Event
	basePath string
	acl      []zk.ACL

	// obs is the block's observability layer; it carries the identity (system,
	// center) every reported attempt and log line is labelled with.
	obs registration.Observer

	// backoffBase/backoffCap pace the re-register retry loop after a session
	// recovery: 1s doubling up to 1min. Fields (not constants) so tests shrink
	// them.
	backoffBase time.Duration
	backoffCap  time.Duration

	// state and reRegister are the session monitor's seams: the real
	// implementations read Conn.State and re-run the node-creation step, and
	// tests replace them to drive loss/recovery without an ensemble.
	state      func() zk.State
	reRegister func(reg discovery.Instance) error

	mu   sync.Mutex
	regs map[string]discovery.Instance // znode path -> last advertised value

	done     chan struct{}
	doneOnce sync.Once

	// bgCtx is the application's context, the one the loops log against.
	// It only carries the log identity: done, not bgCtx, is what stops them.
	bgCtx context.Context
}

// Close stops the session monitor. It is idempotent. It does NOT close the
// ensemble connection — the owner (zkCenter, or the fallback connection built
// by NewServer) does.
func (r *zkRegistry) Close() {
	r.doneOnce.Do(func() {
		close(r.done)
	})
}

// newZookeeperRegistry returns a registry writing through conn (the shared
// center connection; the ensemble was already probed when conn was built)
// with c's base path. events is the connection's event channel (the second
// return of zk.Connect), the session-change signal monitorSession waits on.
// It does NOT close conn — the owner (zkCenter) does.
func newZookeeperRegistry(bgCtx context.Context, c ZookeeperConfig, conn *zk.Conn, events <-chan zk.Event, obs registration.Observer) (*zkRegistry, error) {
	if conn == nil {
		return nil, errutil.Explain(nil, "discovery-zookeeper: nil zookeeper connection")
	}
	r := &zkRegistry{
		conn:        conn,
		events:      events,
		basePath:    strings.TrimRight(c.BasePath, "/"),
		acl:         zk.WorldACL(zk.PermAll),
		backoffBase: time.Second,
		backoffCap:  time.Minute,
		obs:         obs,
		regs:        map[string]discovery.Instance{},
		done:        make(chan struct{}),
		bgCtx:       bgCtx,
	}
	r.state = r.conn.State
	r.reRegister = func(reg discovery.Instance) error { return r.createNode(reg) }
	go r.monitorSession()
	return r, nil
}

// instanceID returns the instance id within the service: the caller-supplied ID,
// or a stable one derived from the service name and advertised address.
func instanceID(reg discovery.Instance) string {
	if reg.ID != "" {
		return reg.ID
	}
	return reg.ServiceName + "-" + reg.Addr
}

// pathFor returns the znode an instance is written to: basePath/service/id.
func (r *zkRegistry) pathFor(reg discovery.Instance) string {
	return r.basePath + "/" + reg.ServiceName + "/" + instanceID(reg)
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

// Register writes reg as an ephemeral znode, creating the persistent parent
// directories on demand. Re-registering the same instance replaces the node so
// the entry is refreshed rather than duplicated. The advertised value is also
// remembered so the session monitor can re-create the node (with its latest
// weight) after a session loss.
func (r *zkRegistry) Register(ctx context.Context, reg discovery.Instance) error {
	if reg.Addr == "" {
		return errutil.Explain(nil, "discovery-zookeeper: addr is required")
	}
	reg.Weight = normalizeWeight(reg.Weight)
	if err := registration.RegisterAttempt(ctx, r.obs, reg.ServiceName, registration.ReasonInitial, func(context.Context) error {
		return r.createNode(reg)
	}); err != nil {
		return err
	}
	r.mu.Lock()
	r.regs[r.pathFor(reg)] = reg
	r.mu.Unlock()
	return nil
}

// createNode performs the raw znode write: marshal, create persistent parents,
// then create (or replace) the ephemeral leaf. It is the single (re-)creation
// step used by Register and by the session monitor's recovery loop.
func (r *zkRegistry) createNode(reg discovery.Instance) error {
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
		return errutil.Explain(err, "discovery-zookeeper: marshal instance %q", reg.ServiceName)
	}

	path := r.pathFor(reg)
	if err := r.ensureParents(path); err != nil {
		return err
	}
	// An ephemeral node from a previous session may linger briefly; replace it so
	// a restart refreshes the entry instead of failing on ErrNodeExists.
	if _, err := r.conn.Create(path, val, zk.FlagEphemeral, r.acl); err != nil {
		if !errors.Is(err, zk.ErrNodeExists) {
			return errutil.Explain(err, "discovery-zookeeper: create %q", path)
		}
		if err := r.conn.Delete(path, -1); err != nil && !errors.Is(err, zk.ErrNoNode) {
			return errutil.Explain(err, "discovery-zookeeper: replace %q", path)
		}
		if _, err := r.conn.Create(path, val, zk.FlagEphemeral, r.acl); err != nil {
			return errutil.Explain(err, "discovery-zookeeper: recreate %q", path)
		}
	}
	return nil
}

// UpdateWeight rewrites reg's znode with a new weight. The node is set in
// place — not deleted and recreated — so the ephemeral owner and the watchers
// are undisturbed and a discovery backend simply sees the new value. A weight
// of 0 is the drain signal: it serializes as an omitted weight field, which
// readers reconstruct as 0 and exclude from picking.
func (r *zkRegistry) UpdateWeight(ctx context.Context, reg discovery.Instance, weight int) error {
	weight = normalizeWeight(weight)
	val, err := json.Marshal(instanceValue{
		ServiceName: reg.ServiceName,
		Addr:        reg.Addr,
		Weight:      weight,
		Version:     reg.Version,
		Zone:        reg.Zone,
		Scheme:      reg.Scheme,
		Metadata:    reg.Metadata,
	})
	if err != nil {
		return errutil.Explain(err, "discovery-zookeeper: marshal instance %q", reg.ServiceName)
	}
	path := r.pathFor(reg)
	if _, stat, err := r.conn.Exists(path); err != nil {
		return errutil.Explain(err, "discovery-zookeeper: stat %q", path)
	} else if stat == nil {
		return errutil.Explain(nil, "discovery-zookeeper: update weight for unregistered instance %q", path)
	}
	if err := registration.WeightChange(ctx, r.obs, reg.ServiceName, func(context.Context) error {
		_, err := r.conn.Set(path, val, -1)
		return err
	}); err != nil {
		return errutil.Explain(err, "discovery-zookeeper: update weight set %q", path)
	}
	// Remember the new weight so a post-recovery re-create advertises it.
	r.mu.Lock()
	if last, ok := r.regs[path]; ok {
		last.Weight = weight
		r.regs[path] = last
	}
	r.mu.Unlock()
	return nil
}

// Deregister removes the instance znode. It is idempotent: deregistering an
// instance that is not registered (ErrNoNode) is a no-op.
func (r *zkRegistry) Deregister(ctx context.Context, reg discovery.Instance) error {
	path := r.pathFor(reg)
	r.mu.Lock()
	delete(r.regs, path)
	r.mu.Unlock()
	return registration.DeregisterAttempt(ctx, r.obs, reg.ServiceName, func(context.Context) error {
		err := r.conn.Delete(path, -1)
		if errors.Is(err, zk.ErrNoNode) {
			return nil // already gone: the desired end state holds, so this is a success
		}
		if err != nil {
			return errutil.Explain(err, "discovery-zookeeper: delete %q", path)
		}
		return nil
	})
}

// monitorSession waits on the connection's session events. Leaving
// StateHasSession means the session is going away (or already expired) and the
// ephemeral nodes will vanish with it; returning to StateHasSession after a
// loss triggers re-creation of every registered node. Events are only the
// wake-up signal: the state is read through r.state() (Conn.State), so an
// event's own State is never trusted and a coalesced or repeated event is
// harmless. Re-creating after a mere blip (a reconnect that never expired the
// session) is harmless too: Register replaces the node, so the entry is
// refreshed rather than duplicated.
func (r *zkRegistry) monitorSession() {
	// Seed from the current state so an initial StateConnecting event during
	// startup is not reported as a lost session.
	degraded := r.state() != zk.StateHasSession
	for {
		select {
		case <-r.done:
			return
		case ev, ok := <-r.events:
			if !ok {
				return
			}
			if ev.Type != zk.EventSession {
				continue
			}
			wasDegraded := degraded
			// Plain assignment, not :=, so degraded carries across events.
			var heal bool
			degraded, heal = reconcileSession(degraded, r.state())
			if degraded && !wasDegraded {
				st := r.state()
				err := errutil.Explain(nil, "zookeeper session lost in state %s; registered nodes will be re-created", st)
				log.Error(r.bgCtx, starterTag, err, "zookeeper session lost; registered nodes are gone or going, they will be re-created once the session is re-established",
					log.String("system", r.obs.System()),
					log.String("center", r.obs.Center()),
					log.String("state", st.String()))
			}
			if heal {
				r.healAll()
			}
		}
	}
}

// reconcileSession folds the observed connection state into the degraded flag.
// It reports whether the session must be considered lost, and whether the
// session just recovered (a degraded session observed alive again) — the signal
// to re-create the registered nodes.
func reconcileSession(degraded bool, st zk.State) (stillDegraded, heal bool) {
	if st == zk.StateHasSession {
		return false, degraded
	}
	return true, false
}

// healAll re-creates every registered node after a session recovery. A failed
// attempt (the session is not usable yet) is retried with exponential backoff
// (1s doubling, capped at 1min) until all nodes are back or Close is called.
func (r *zkRegistry) healAll() {
	if r.tracked() == 0 {
		return
	}
	backoff := r.backoffBase
	for {
		select {
		case <-r.done:
			return
		default:
		}
		if service, err := r.reRegisterAll(); err == nil {
			log.Info(r.bgCtx, starterTag, "re-created registered zookeeper node(s) after session recovery",
				log.String("system", r.obs.System()),
				log.String("center", r.obs.Center()),
				log.String("operation", "register"),
				log.String("reason", registration.ReasonSelfHeal))
			return
		} else {
			log.Error(r.bgCtx, starterTag, err, "re-create zookeeper node(s) failed; retrying",
				log.String("system", r.obs.System()),
				log.String("center", r.obs.Center()),
				log.String("operation", "register"),
				log.String("reason", registration.ReasonSelfHeal),
				log.String("service", service),
				log.String("status", registration.StatusOf(err)),
				log.String("backoff", backoff.String()))
		}
		select {
		case <-r.done:
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > r.backoffCap {
			backoff = r.backoffCap
		}
	}
}

// tracked reports how many instances are currently registered with this
// registry, the heal set healAll walks.
func (r *zkRegistry) tracked() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.regs)
}

// reRegisterAll re-runs the node-creation step for every tracked instance.
// The first failure aborts the pass; healAll retries the whole pass, and
// createNode is idempotent so partial progress is not a problem.
// reRegisterAll returns the service whose re-creation failed, if any, so the
// caller's log line can carry the identity that joins it to the registration
// metric for that instance.
func (r *zkRegistry) reRegisterAll() (string, error) {
	r.mu.Lock()
	regs := make([]discovery.Instance, 0, len(r.regs))
	for _, reg := range r.regs {
		regs = append(regs, reg)
	}
	r.mu.Unlock()
	for _, reg := range regs {
		// Each re-creation is a registration attempt of its own: it reports as
		// self_heal so a dashboard can tell "the ensemble lost my node" from the
		// initial publish, and healAll retrying the whole pass reports again.
		if err := registration.RegisterAttempt(r.bgCtx, r.obs, reg.ServiceName, registration.ReasonSelfHeal, func(context.Context) error {
			return r.reRegister(reg)
		}); err != nil {
			return reg.ServiceName, err
		}
	}
	return "", nil
}

// ensureParents creates every persistent ancestor of path that does not yet
// exist (the leaf itself is created separately as ephemeral).
func (r *zkRegistry) ensureParents(path string) error {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	cur := ""
	// Every segment except the last is a persistent directory znode.
	for _, seg := range segments[:len(segments)-1] {
		cur += "/" + seg
		ok, _, err := r.conn.Exists(cur)
		if err != nil {
			return errutil.Explain(err, "discovery-zookeeper: stat parent %q", cur)
		}
		if ok {
			continue
		}
		if _, err := r.conn.Create(cur, nil, 0, r.acl); err != nil && !errors.Is(err, zk.ErrNodeExists) {
			return errutil.Explain(err, "discovery-zookeeper: create parent %q", cur)
		}
	}
	return nil
}
