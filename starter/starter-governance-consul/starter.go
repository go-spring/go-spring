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

// Package StarterGovernanceConsul adapts Consul KV as a governance rule source:
//
//	spring.governance.source.backend=consul
//	spring.governance.source.address=127.0.0.1:8500
//	spring.governance.source.app-name=order
//
// Each root's KV key defaults to <app-name>/governance/<root>.yaml; an explicit
// spring.governance.source.key.<root> entry overrides it. A document missing at
// a derived key leaves that root unconfigured; a missing explicit key fails
// startup. Each root gets its own Source[T], watched with a Consul blocking
// query; a bad value keeps the last good snapshot.
package StarterGovernanceConsul

import (
	"context"
	"reflect"
	"strconv"
	"time"

	"github.com/hashicorp/consul/api"
	"go-spring.org/cloud/actuator/health"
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
	StarterConsul "go-spring.org/starter-consul"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/goutil"
)

var starterTag = log.RegisterAppTag("governance", "consul")

const (
	sourcePrefix = "spring.governance.source"
	keyPrefix    = "spring.governance.source.key"
)

var governanceRoots = map[string]func(gs.BeanProvider, string, string, bool){
	"loadbalance":    provideConsulSource[govloadbalance.Settings],
	"timeoutretry":   provideConsulSource[resilience.TimeoutRetrySettings],
	"ratelimit":      provideConsulSource[resilience.RateLimitSettings],
	"circuitbreaker": provideConsulSource[resilience.BreakerSettings],
	"admission":      provideConsulSource[govadmission.Settings],
	"fault":          provideConsulSource[fault.Document],
}

func init() {
	starter.Component("governance-consul",
		starter.Kind("governance"),
		starter.Claims("${spring.governance.source}", "consul"),
		starter.Config[transportConfig](),
	)
	// One module owns the source block: a configured block without a backend is
	// a configuration error, a block naming another backend belongs to that
	// starter, and the rest binds and registers this backend.
	gs.Module(gs.OnProperty(sourcePrefix), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		if v, _ := p.Value(sourcePrefix + ".backend"); v != "consul" {
			if v != "" {
				return nil
			}
			return errutil.Explain(nil, "governance consul source: %q is required", sourcePrefix+".backend")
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
		r.Provide(newConsulHub, gs.ContextArg(), gs.ValueArg(c)).Name("governance-consul.hub")
		if c.Health {
			r.Provide(func(hub *consulHub) *health.Indicator {
				return &health.Indicator{Name: "governance-consul", Probe: hub.cli.Probe}
			}).Name("governance-consul")
		}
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
				"governance consul source: unknown root %q (want loadbalance, timeoutretry, ratelimit, circuitbreaker, admission or fault)", root)
		}
		if v, _ := p.Value(keyPrefix + "." + root); v == "" {
			return nil, errutil.Explain(nil, "governance consul source: root %q has an empty key", root)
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
			"governance consul source: backend is consul but neither %q nor %q has entries",
			keyPrefix, sourcePrefix+".app-name")
	}
	return plans, nil
}

func provideConsulSource[T any](r gs.BeanProvider, root, key string, optional bool) {
	r.Provide(func(cp context.Context, hub *consulHub) (*ConsulSource[T], error) {
		return newConsulSource[T](cp, hub, key, optional)
	}, gs.ContextArg()).
		Name("governance-consul." + root).
		Destroy((*ConsulSource[T]).Close).
		As[source.Source[T]]().
		As[gs.Runner]().
		Caller(1)
}

// consulClient is the KV view the source needs; *StarterConsul.Client satisfies
// it and tests can stand in a fake.
type consulClient interface {
	Get(ctx context.Context, key string, q *api.QueryOptions) (*api.KVPair, *api.QueryMeta, error)
	Probe(ctx context.Context) error
}

type consulHub struct {
	cli        consulClient
	address    string
	datacenter string
	format     string
}

func newConsulHub(cp context.Context, c transportConfig) (*consulHub, error) {
	cli, err := StarterConsul.New(c.Settings)
	if err != nil {
		return nil, errutil.Explain(err, "governance consul source: create client for %s failed", c.Address)
	}
	if c.Ping {
		ctx, cancel := context.WithTimeout(cp, c.PingTimeout)
		defer cancel()
		if err := cli.Probe(ctx); err != nil {
			return nil, errutil.Explain(err, "governance consul source: startup probe failed")
		}
	}
	return &consulHub{cli: cli, address: c.Address, datacenter: c.Datacenter, format: c.Format}, nil
}

// ConsulSource is a source.Source[T] backed by one Consul KV key. The initial
// read seeds the snapshot (a missing explicit key fails construction); the
// blocking query then re-parses each PUT and pushes when the rules changed.
type ConsulSource[T any] struct {
	hub       *consulHub
	key       string
	format    string
	lastIndex uint64
	cancel    context.CancelFunc

	// PushSource is the internal commit path; callers must use Source methods.
	*source.PushSource[T]
}

func newConsulSource[T any](seedCtx context.Context, hub *consulHub, key string, optional bool) (*ConsulSource[T], error) {
	format := hub.format
	ctx, cancel := context.WithTimeout(seedCtx, 5*time.Second)
	defer cancel()
	pair, meta, err := hub.cli.Get(ctx, key, &api.QueryOptions{Datacenter: hub.datacenter})
	if err != nil {
		return nil, errutil.Explain(err, "governance consul source: get %s failed", key)
	}
	if pair == nil {
		if !optional {
			return nil, errutil.Explain(nil, "governance consul source: key %s is empty", key)
		}
		var idx uint64
		if meta != nil {
			idx = meta.LastIndex
		}
		ps := source.NewPushSource(*new(T), "consul:"+key)
		return &ConsulSource[T]{hub: hub, key: key, format: format, PushSource: ps, lastIndex: idx}, nil
	}
	cfg, err := source.Parse[T](key, pair.Value, format)
	if err != nil {
		return nil, err
	}
	ps := source.NewPushSource(cfg, "consul:"+key)
	ps.Push(seedCtx, source.Snapshot[T]{
		Value:   cfg,
		Version: strconv.FormatUint(pair.ModifyIndex, 10),
	})
	idx := pair.ModifyIndex
	if meta != nil && meta.LastIndex > idx {
		idx = meta.LastIndex
	}
	return &ConsulSource[T]{hub: hub, key: key, format: format, lastIndex: idx, PushSource: ps}, nil
}

// Run starts the blocking-query watch (the gs Runner hook, after wiring so the
// control plane has subscribed). The stream ctx carries the source identity on
// the app ctx; Close cancels it.
func (s *ConsulSource[T]) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(log.WithFields(ctx,
		log.String("source", "consul"),
		log.String("key", s.key),
		log.String("address", s.hub.address),
		log.String("datacenter", s.hub.datacenter),
	))
	s.cancel = cancel
	goutil.Go(ctx, s.watch, goutil.InheritCancel)
	return nil
}

// Close stops the watch. The client belongs to the hub and needs no close.
func (s *ConsulSource[T]) Close() error {
	s.cancel()
	return nil
}

func (s *ConsulSource[T]) watch(ctx context.Context) {
	lastIndex := s.lastIndex
	for {
		if ctx.Err() != nil {
			return
		}
		q := &api.QueryOptions{
			Datacenter: s.hub.datacenter,
			WaitIndex:  lastIndex,
			WaitTime:   5 * time.Minute,
		}
		qctx, cancel := context.WithTimeout(ctx, 5*time.Minute+30*time.Second)
		pair, meta, err := s.hub.cli.Get(qctx, s.key, q)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Warn(ctx, starterTag, "consul governance watch failing; changes are missed until it recovers", log.Err(err))
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}
		if meta.LastIndex < lastIndex {
			lastIndex = 0
			continue
		}
		if meta.LastIndex <= lastIndex {
			continue
		}
		lastIndex = meta.LastIndex
		if pair == nil {
			log.Warn(ctx, starterTag, "consul governance key deleted; keeping last good config")
			continue
		}
		s.apply(ctx, pair.Value, strconv.FormatUint(meta.LastIndex, 10))
	}
}

func (s *ConsulSource[T]) apply(ctx context.Context, data []byte, version string) {
	cfg, err := source.Parse[T](s.key, data, s.format)
	if err != nil {
		log.Error(ctx, starterTag, err, "governance consul source got an invalid value (keeping last good config)")
		return
	}
	if reflect.DeepEqual(s.Snapshot().Value, cfg) {
		return
	}
	s.Push(ctx, source.Snapshot[T]{Value: cfg, Version: version})
}
