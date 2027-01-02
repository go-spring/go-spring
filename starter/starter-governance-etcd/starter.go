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

// Package StarterGovernanceEtcd adapts etcd as a governance rule source. A
// deployment has ONE transport — one etcd client, one backend — but each
// control-plane root addresses its own document:
//
//	spring.governance.source.backend=etcd
//	spring.governance.source.endpoints=127.0.0.1:2379
//	spring.governance.source.app-name=order
//
// Each root's key defaults to /<app-name>/governance/<root>.yaml; an explicit
// spring.governance.source.key.<root> entry overrides it. A document missing at
// a derived key leaves that root unconfigured; a missing explicit key fails
// startup.
//
// Every configured root gets its own [source.Source] instance, watched on its
// own key; a root with no entry keeps its unconfigured default source. The
// roots and their document types are fixed vocabulary (loadbalance,
// timeoutretry, ratelimit, circuitbreaker, admission, fault), so an unknown
// entry name is a typo and fails at wiring.
//
// The rule document is governance's own, not an application-config import, so
// enabling governance never turns on app-property refresh and vice versa; this
// module is therefore separate from starter-config-etcd even though both speak
// to etcd. The client belongs to the transport, not to one root's source, so
// every root shares it; the sources only own their watch.
package StarterGovernanceEtcd

import (
	"context"
	"reflect"
	"strconv"
	"time"

	"go-spring.org/cloud/governance/capability/source"
	_ "go-spring.org/cloud/governance/controlplane/admission"
	_ "go-spring.org/cloud/governance/controlplane/circuitbreaker"
	"go-spring.org/cloud/governance/controlplane/fault"
	_ "go-spring.org/cloud/governance/controlplane/loadbalance"
	_ "go-spring.org/cloud/governance/controlplane/ratelimit"
	_ "go-spring.org/cloud/governance/controlplane/timeoutretry"
	govadmission "go-spring.org/cloud/governance/dataplane/inbound/admission"
	govloadbalance "go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	StarterEtcd "go-spring.org/starter-etcd"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/goutil"
	"go-spring.org/stdlib/timeutil"
	clientv3 "go.etcd.io/etcd/client/v3"
)

// The centers that consume what these sources feed: gs registers beans in
// package init(), and Go's import graph is the component scan — without
// these imports the roots do not exist in the binary and the sources feed
// nobody. `controlplane/fault` is imported non-blank for fault.Document.

var starterTag = log.RegisterAppTag("governance", "etcd")

const (
	// sourcePrefix is the transport block: backend + connection knobs.
	sourcePrefix = "spring.governance.source"
	// keyPrefix is the locator table: root → etcd key holding that root's
	// document. The table name (`key`) states what the values are, so a
	// different backend contributes its own table (`data-id`, `path`, ...).
	keyPrefix = "spring.governance.source.key"
)

// governanceRoots maps a source-document root to the bean wiring that turns its
// locator into a Source[T]. The root name is FIXED vocabulary — an entry per
// root is the whole table, and an unknown name is a typo to reject.
var governanceRoots = map[string]func(gs.BeanProvider, string, string, bool){
	"loadbalance":    provideEtcdSource[govloadbalance.Settings],
	"timeoutretry":   provideEtcdSource[resilience.TimeoutRetrySettings],
	"ratelimit":      provideEtcdSource[resilience.RateLimitSettings],
	"circuitbreaker": provideEtcdSource[resilience.BreakerSettings],
	"admission":      provideEtcdSource[govadmission.Settings],
	"fault":          provideEtcdSource[fault.Document],
}

// init declares the component and registers its conditional module. gs-schema
// joins the declaration with the conf.Bind call below: the claim, the backend
// and the bound type must agree, and the generated schema is derived from
// transportConfig.
func init() {
	starter.Component("governance-etcd",
		starter.Kind("governance"),
		starter.Claims("${spring.governance.source}", "etcd"),
		starter.Config[transportConfig](),
	)
	// One module owns the source block: a configured block without a backend is
	// a configuration error, a block naming another backend belongs to that
	// starter, and the rest binds and registers this backend.
	gs.Module(gs.OnProperty(sourcePrefix), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		if v, _ := p.Value(sourcePrefix + ".backend"); v != "etcd" {
			if v != "" {
				return nil
			}
			return errutil.Explain(nil, "governance etcd source: %q is required", sourcePrefix+".backend")
		}
		var c transportConfig
		if err := conf.Bind(p, &c, "${spring.governance.source}"); err != nil {
			return err
		}
		plans, err := planRoots(c, p)
		if err != nil {
			return err
		}
		for _, pl := range plans {
			governanceRoots[pl.root](r, pl.root, pl.key, pl.optional)
		}
		// One client per process, shared by every root's source; the sources
		// only own their watch. gs destroys the sources before the hub, so no
		// watch outlives the client.
		r.Provide(newEtcdHub, gs.ContextArg(), gs.ValueArg(c)).Name("governance-etcd.hub").Destroy((*etcdHub).Close)
		return nil
	})
}

// rootPlan is one configured governance root and its resolved key.
type rootPlan struct {
	root     string
	key      string
	optional bool
}

// planRoots validates the explicit key table and resolves every root's key,
// deriving it from app-name when the root has no explicit entry.
func planRoots(c transportConfig, p flatten.Storage) ([]rootPlan, error) {
	children := map[string]struct{}{}
	p.MapKeys(keyPrefix, children)
	for root := range children {
		if _, ok := governanceRoots[root]; !ok {
			return nil, errutil.Explain(nil,
				"governance etcd source: unknown root %q (want loadbalance, timeoutretry, ratelimit, circuitbreaker, admission or fault)", root)
		}
		if v, _ := p.Value(keyPrefix + "." + root); v == "" {
			return nil, errutil.Explain(nil, "governance etcd source: root %q has an empty key", root)
		}
	}

	var plans []rootPlan
	for _, e := range []struct{ root, key string }{
		{"loadbalance", c.Key.Loadbalance},
		{"timeoutretry", c.Key.TimeoutRetry},
		{"ratelimit", c.Key.RateLimit},
		{"circuitbreaker", c.Key.CircuitBreaker},
		{"admission", c.Key.Admission},
		{"fault", c.Key.Fault},
	} {
		key, optional := e.key, false
		if key == "" {
			if c.AppName == "" {
				continue
			}
			key, optional = defaultKey(c.AppName, e.root), true
		}
		plans = append(plans, rootPlan{root: e.root, key: key, optional: optional})
	}
	if len(plans) == 0 {
		return nil, errutil.Explain(nil,
			"governance etcd source: backend is etcd but neither %q nor %q has entries",
			keyPrefix, sourcePrefix+".app-name")
	}
	return plans, nil
}

// provideEtcdSource registers one root's Source[T]. The constructor captures the
// already-bound key and whether it was derived from the app name (a missing
// document at a derived key means "not configured", not a startup error); the
// shared hub is injected.
func provideEtcdSource[T any](r gs.BeanProvider, root, key string, optional bool) {
	r.Provide(func(cp context.Context, hub *etcdHub) (*EtcdSource[T], error) {
		return newEtcdSource[T](cp, hub, key, optional)
	}, gs.ContextArg()).
		Name("governance-etcd." + root).
		Destroy((*EtcdSource[T]).Close).
		As[source.Source[T]]().
		As[gs.Runner]().
		Caller(1)
}

// etcdKV is the subset of *clientv3.Client the source needs — an interface so
// tests can drive the push chain without a live etcd.
type etcdKV interface {
	Get(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.GetResponse, error)
	Watch(ctx context.Context, key string, opts ...clientv3.OpOption) clientv3.WatchChan
	Close() error
}

// etcdHub is the one transport instance of the block: the etcd client shared by
// all roots, plus the document-format override. It owns the client's lifetime;
// the per-root sources watch through it.
type etcdHub struct {
	cli    etcdKV
	format string
	probe  func(context.Context) error
}

// newEtcdHub builds the client from the bound transport config and, when Ping
// is set, probes the cluster. The probe is the fail-fast: an unreachable
// cluster fails startup here, once per process. With Ping off (the default)
// construction stays lazy like the SDK's: no key is read until a source seeds
// its snapshot.
func newEtcdHub(cp context.Context, c transportConfig) (*etcdHub, error) {
	cli, err := StarterEtcd.New(c.Settings)
	if err != nil {
		return nil, errutil.Explain(err, "governance etcd source: create client for %v failed", c.Endpoints)
	}
	if c.Ping {
		pctx, cancel := context.WithTimeout(cp, c.PingTimeout)
		defer cancel()
		if err := cli.Probe(pctx); err != nil {
			_ = cli.Close()
			return nil, errutil.Explain(err, "governance etcd source: startup probe failed")
		}
	}
	return &etcdHub{cli: cli, format: c.Format, probe: cli.Probe}, nil
}

// Close closes the shared client. It runs after the sources' Destroy hooks
// (gs destroys in reverse construction order).
func (h *etcdHub) Close() error {
	return h.cli.Close()
}

// EtcdSource is a source.Source[T] backed by one etcd key. The initial Get
// seeds the snapshot (a missing key or bad document fails construction, so a
// misconfigured path surfaces at startup); the Watch stream then delivers each
// PUT from the revision that Get observed onward, which re-parses through
// source.Parse and pushes when the rules actually changed. A bad value keeps
// the last good snapshot and logs.
type EtcdSource[T any] struct {
	hub    *etcdHub
	key    string
	format string
	doc    string // latest document bytes (for dedupe before parsing)
	rev    int64  // cluster revision the last read observed; the watch starts after it

	// source.PushSource[T] is embedded so this transport inherits the [Source]
	// read and subscribe pair (the watch stream feeds it through apply).
	// Embedding also promotes Push — the INTERNAL commit path that skips apply's
	// parse and change-dedup guards — so callers must never call Push directly.
	*source.PushSource[T]

	// cancel stops the watch stream. It is set by Run and called by Close with
	// no lock: gs runs Init synchronously while wiring the bean and Destroy
	// exactly once at shutdown, so Close runs at most once and only in that
	// order — the nil check tolerates a source dropped without ever being
	// initialized. The client is the hub's, not the source's.
	cancel context.CancelFunc
}

// newEtcdSource seeds the snapshot from the key's current value. The Get is
// bounded by a timeout on top of the caller's ctx (the injected app ctx). When
// optional is true (the key was derived from the app name) an absent key seeds
// an empty snapshot and keeps watching, so the root stays unconfigured without
// failing startup; an explicitly configured key still fails fast.
func newEtcdSource[T any](seedCtx context.Context, hub *etcdHub, key string, optional bool) (*EtcdSource[T], error) {
	format := hub.format
	ctx, cancel := context.WithTimeout(seedCtx, 5*time.Second)
	defer cancel()
	resp, err := hub.cli.Get(ctx, key)
	if err != nil {
		return nil, errutil.Explain(err, "governance etcd source: get %s failed", key)
	}
	if len(resp.Kvs) == 0 {
		if !optional {
			return nil, errutil.Explain(nil, "governance etcd source: key %s is empty", key)
		}
		ps := source.NewPushSource(*new(T), "etcd:"+key)
		return &EtcdSource[T]{hub: hub, key: key, format: format, rev: resp.Header.Revision, PushSource: ps}, nil
	}
	kvFirst := resp.Kvs[0]
	doc := string(kvFirst.Value)
	cfg, err := source.Parse[T](key, []byte(doc), format)
	if err != nil {
		return nil, err
	}
	ps := source.NewPushSource(cfg, "etcd:"+key)
	ps.Push(seedCtx, source.Snapshot[T]{
		Value:   cfg,
		Version: strconv.FormatInt(kvFirst.ModRevision, 10),
	})
	return &EtcdSource[T]{hub: hub, key: key, format: format, doc: doc, rev: resp.Header.Revision, PushSource: ps}, nil
}

// Run starts the watch (the gs Runner hook, after wiring so the control plane
// has subscribed). The stream ctx carries the key field once, on the app ctx;
// Close cancels it.
func (s *EtcdSource[T]) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(log.WithFields(ctx,
		log.String("source", "etcd"),
		log.String("key", s.key),
	))
	s.cancel = cancel
	goutil.Go(ctx, s.watch, goutil.InheritCancel)
	return nil
}

// watch streams the key's changes until Close. Each subscription starts right
// after the revision the last read observed, so a change that landed between
// that read and the subscription is replayed instead of lost. Watch responses
// without events (auth refreshes) are ignored.
func (s *EtcdSource[T]) watch(ctx context.Context) {
	for {
		var opts []clientv3.OpOption
		if s.rev > 0 {
			opts = append(opts, clientv3.WithRev(s.rev+1))
		}
		for wr := range s.hub.cli.Watch(ctx, s.key, opts...) {
			if err := wr.Err(); err != nil && ctx.Err() == nil {
				log.Warn(ctx, starterTag, "governance etcd source: watch failed; changes are missed until it recovers", log.Err(err))
			}
			if wr.CompactRevision != 0 {
				// The revisions since rev were compacted away, so the events in
				// between cannot be replayed: re-read the key once, then
				// subscribe again from where that read landed.
				s.reseed(ctx)
				break
			}
			for _, ev := range wr.Events {
				switch ev.Type {
				case clientv3.EventTypePut:
					if data := string(ev.Kv.Value); data != s.doc {
						s.apply(ctx, data, strconv.FormatInt(ev.Kv.ModRevision, 10))
					}
				case clientv3.EventTypeDelete:
					log.Warn(ctx, starterTag, "governance etcd key deleted; keeping last good config")
				}
			}
		}
		// A stream that ends while ctx is still live ended on its own (an
		// unrecoverable error): wait a fixed interval, then subscribe again from
		// the revision the last read observed, replaying whatever was missed.
		if !timeutil.Sleep(ctx, time.Second) {
			return
		}
	}
}

// reseed re-reads the key and pushes what it holds now. It runs after a
// compaction. When the read fails the next subscription starts at the current
// revision instead of asking again for one that no longer exists.
func (s *EtcdSource[T]) reseed(ctx context.Context) {
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, err := s.hub.cli.Get(rctx, s.key)
	if err != nil {
		log.Warn(ctx, starterTag, "governance etcd source: re-read after compaction failed; watching from the current revision", log.Err(err))
		s.rev = 0
		return
	}
	s.rev = resp.Header.Revision
	for _, kv := range resp.Kvs {
		s.apply(ctx, string(kv.Value), strconv.FormatInt(kv.ModRevision, 10))
	}
}

// Close stops the watch stream. The client belongs to the hub and is closed
// there, after every source has been destroyed.
func (s *EtcdSource[T]) Close() error {
	s.cancel()
	return nil
}

// apply parses one delivered value and, when the rules actually changed,
// pushes it. Bad values push nothing and keep the last good snapshot. The
// stream ctx already carries the key field, and the pushed snapshot keeps it.
func (s *EtcdSource[T]) apply(ctx context.Context, data, version string) {
	cfg, err := source.Parse[T](s.key, []byte(data), s.format)
	if err != nil {
		log.Error(ctx, starterTag, err, "governance etcd source got an invalid value (keeping last good config)")
		return
	}
	s.doc = data
	if reflect.DeepEqual(s.Snapshot().Value, cfg) {
		return
	}
	s.Push(ctx, source.Snapshot[T]{Value: cfg, Version: version})
}
