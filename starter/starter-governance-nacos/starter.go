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

// Package StarterGovernanceNacos adapts Nacos as a governance rule source. A
// deployment has ONE transport — one Nacos config client, one backend — but each
// control-plane root addresses its own document:
//
//	spring.governance.source.backend=nacos
//	spring.governance.source.server=127.0.0.1:8848
//	spring.governance.source.app-name=order
//
// Each root's dataId defaults to <app-name>-governance-<root>.yaml; an explicit
// spring.governance.source.data-id.<root> entry overrides it. A document
// missing at a derived dataId leaves that root unconfigured; a missing explicit
// dataId fails startup.
//
// Every configured root gets its own [source.Source] instance, listening on its
// own dataId; a root with no entry keeps its unconfigured default source. The
// roots and their document types are fixed vocabulary (loadbalance,
// timeoutretry, ratelimit, circuitbreaker, admission, fault), so an unknown
// entry name is a typo and fails at wiring.
//
// The rule document is governance's own, not an application-config import, so
// enabling governance never turns on app-property refresh and vice versa; this
// module is therefore separate from starter-config-nacos even though both speak
// to Nacos. The client belongs to the transport, not to one root's source, so
// every root shares it; the sources only own their listener.
package StarterGovernanceNacos

import (
	"context"
	"reflect"
	"strings"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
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
	StarterNacos "go-spring.org/starter-nacos"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/randutil"
	// The centers that consume what these sources feed: gs registers beans in
	// package init(), and Go's import graph is the component scan — without
	// these imports the roots do not exist in the binary and the sources feed
	// nobody. `controlplane/fault` is imported non-blank for fault.Document.
)

var starterTag = log.RegisterAppTag("governance", "nacos")

const (
	// sourcePrefix is the transport block: backend + connection knobs.
	sourcePrefix = "spring.governance.source"
	// dataIDPrefix is the locator table: root → Nacos dataId holding that
	// root's document. The table name (`data-id`) states what the values are,
	// so a different backend contributes its own table (`key`, `path`, ...).
	dataIDPrefix = "spring.governance.source.data-id"
)

// governanceRoots maps a source-document root to the bean wiring that turns its
// locator into a Source[T]. The root name is FIXED vocabulary — an entry per
// root is the whole table, and an unknown name is a typo to reject.
var governanceRoots = map[string]func(gs.BeanProvider, string, string, bool){
	"loadbalance":    provideNacosSource[govloadbalance.Settings],
	"timeoutretry":   provideNacosSource[resilience.TimeoutRetrySettings],
	"ratelimit":      provideNacosSource[resilience.RateLimitSettings],
	"circuitbreaker": provideNacosSource[resilience.BreakerSettings],
	"admission":      provideNacosSource[govadmission.Settings],
	"fault":          provideNacosSource[fault.Document],
}

// init declares the component and registers its conditional module. gs-schema
// joins the declaration with the conf.Bind call below: the claim, the backend
// and the bound type must agree, and the generated schema is derived from
// transportConfig.
func init() {
	starter.Component("governance-nacos",
		starter.Kind("governance"),
		starter.Claims("${spring.governance.source}", "nacos"),
		starter.Config[transportConfig](),
	)
	// A configured source block without a backend is a configuration error,
	// not a request to skip this starter.
	gs.Module(gs.And(
		gs.OnProperty(sourcePrefix),
		gs.Or(
			gs.Not(gs.OnProperty(sourcePrefix+".backend")),
			gs.OnProperty(sourcePrefix+".backend").HavingValue(""),
		),
	), func(context.Context, gs.BeanProvider, flatten.Storage) error {
		return errutil.Explain(nil, "governance nacos source: %q is required", sourcePrefix+".backend")
	})
	gs.Module(gs.OnProperty(sourcePrefix+".backend").HavingValue("nacos"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		var c transportConfig
		if err := conf.Bind(p, &c, "${spring.governance.source}"); err != nil {
			return err
		}
		plans, err := planRoots(c, p)
		if err != nil {
			return err
		}
		for _, pl := range plans {
			governanceRoots[pl.root](r, pl.root, pl.dataID, pl.optional)
		}
		// One client per process, shared by every root's source; the sources
		// only own their listener. gs destroys the sources before the hub, so
		// no listener outlives the client.
		r.Provide(newNacosHub, gs.IndexArg(0, gs.ValueArg(c))).Name("governance-nacos.hub").Destroy((*nacosHub).Close)
		return nil
	})
}

// rootPlan is one configured governance root and its resolved dataId.
type rootPlan struct {
	root     string
	dataID   string
	optional bool
}

// planRoots validates the explicit data-id table and resolves every root's
// dataId, deriving it from app-name when the root has no explicit entry.
func planRoots(c transportConfig, p flatten.Storage) ([]rootPlan, error) {
	children := map[string]struct{}{}
	p.MapKeys(dataIDPrefix, children)
	for root := range children {
		if _, ok := governanceRoots[root]; !ok {
			return nil, errutil.Explain(nil,
				"governance nacos source: unknown root %q (want loadbalance, timeoutretry, ratelimit, circuitbreaker, admission or fault)", root)
		}
		if v, _ := p.Value(dataIDPrefix + "." + root); v == "" {
			return nil, errutil.Explain(nil, "governance nacos source: root %q has an empty data-id", root)
		}
	}

	var plans []rootPlan
	for _, e := range []struct{ root, dataID string }{
		{"loadbalance", c.DataID.Loadbalance},
		{"timeoutretry", c.DataID.TimeoutRetry},
		{"ratelimit", c.DataID.RateLimit},
		{"circuitbreaker", c.DataID.CircuitBreaker},
		{"admission", c.DataID.Admission},
		{"fault", c.DataID.Fault},
	} {
		dataID, optional := e.dataID, false
		if dataID == "" {
			if c.AppName == "" {
				continue
			}
			dataID, optional = defaultDataID(c.AppName, e.root), true
		}
		plans = append(plans, rootPlan{root: e.root, dataID: dataID, optional: optional})
	}
	if len(plans) == 0 {
		return nil, errutil.Explain(nil,
			"governance nacos source: backend is nacos but neither %q nor %q has entries",
			dataIDPrefix, sourcePrefix+".app-name")
	}
	return plans, nil
}

// provideNacosSource registers one root's Source[T]. The constructor captures
// the already-bound dataId and whether it was derived from the app name (an
// absent document at a derived dataId means "not configured", not a startup
// error); the shared hub is injected.
func provideNacosSource[T any](r gs.BeanProvider, root, dataID string, optional bool) {
	r.Provide(func(cp *gs.ContextProvider, hub *nacosHub) (*NacosSource[T], error) {
		return newNacosSource[T](cp.Context, hub, dataID, optional)
	}).
		Name("governance-nacos." + root).
		Init((*NacosSource[T]).Init).
		Destroy((*NacosSource[T]).Close).
		As[source.Source[T]]().
		Caller(1)
}

// configClient is the narrow view of the shared Nacos config client this source
// needs, kept local so tests can stand in a fake. The concrete
// *StarterNacos.ConfigClient satisfies it.
type configClient interface {
	GetConfig(ctx context.Context, param vo.ConfigParam) (string, error)
	ListenConfig(ctx context.Context, param vo.ConfigParam) error
	CancelListenConfig(ctx context.Context, param vo.ConfigParam) error
	Close() error
}

// nacosHub is the one transport instance of the block: the Nacos config client
// shared by all roots, plus the group and the document-format override. It owns
// the client's lifetime; the per-root sources listen through it.
type nacosHub struct {
	cli    configClient
	group  string
	format string
}

// newNacosHub builds the client from the bound transport config.
func newNacosHub(c transportConfig) (*nacosHub, error) {
	cli, err := StarterNacos.NewConfigClient(c.Settings)
	if err != nil {
		return nil, errutil.Explain(err, "governance nacos source: create client for %s failed", strings.Join(c.Servers, ","))
	}
	return &nacosHub{cli: cli, group: c.Group, format: c.Format}, nil
}

// Close closes the shared client. It runs after the sources' Destroy hooks (gs
// destroys in reverse construction order).
func (h *nacosHub) Close() error {
	return h.cli.Close()
}

// NacosSource is a source.Source[T] backed by one nacos dataId. The initial
// GetConfig seeds the snapshot (a missing or bad document fails construction,
// so a misconfigured dataId surfaces at startup); ListenConfig then delivers
// each published version, which re-parses through source.Parse and pushes
// when the rules actually changed. A bad publish keeps the last good snapshot
// and logs.
type NacosSource[T any] struct {
	hub    *nacosHub
	dataID string
	format string
	doc    string // latest document bytes (for dedupe before parsing)

	// source.PushSource[T] is embedded so this transport inherits the [Source]
	// read and subscribe pair (the nacos listener feeds it through apply).
	// Embedding also promotes Push — the INTERNAL commit path that skips apply's
	// parse and change-dedup guards — so callers must never call Push directly.
	*source.PushSource[T]
}

// newNacosSource seeds the snapshot from the dataId's current content. When
// optional is true (the dataId was derived from the app name) an absent or
// unreadable document seeds an empty snapshot and keeps listening, so the root
// stays unconfigured without failing startup; an explicitly configured dataId
// still fails fast.
func newNacosSource[T any](ctx context.Context, hub *nacosHub, dataID string, optional bool) (*NacosSource[T], error) {
	format := sourceFormat(hub.format, dataID)
	content, err := hub.cli.GetConfig(ctx, vo.ConfigParam{DataId: dataID, Group: hub.group})
	if err != nil {
		if !optional {
			return nil, errutil.Explain(err, "governance nacos source: get %s/%s failed", hub.group, dataID)
		}
		log.Warn(ctx, starterTag, "governance nacos source: derived dataId is not readable (leaving the root unconfigured)",
			log.String("data_id", dataID), log.Err(err))
		return newAbsentNacosSource[T](hub, dataID, format), nil
	}
	if content == "" && optional {
		return newAbsentNacosSource[T](hub, dataID, format), nil
	}
	cfg, err := source.Parse[T](dataID, []byte(content), format)
	if err != nil {
		return nil, err
	}
	ps := source.NewPushSource(cfg, "nacos:"+hub.group+"/"+dataID)
	ps.Push(log.RootFields(), source.Snapshot[T]{
		Value:   cfg,
		Version: source.ContentVersion([]byte(content)),
	})
	return &NacosSource[T]{hub: hub, dataID: dataID, format: format, doc: content, PushSource: ps}, nil
}

// newAbsentNacosSource arms the root with an empty snapshot: the document was
// not found at a derived dataId, so the root stays unconfigured while the
// listener still catches a later publish.
func newAbsentNacosSource[T any](hub *nacosHub, dataID, format string) *NacosSource[T] {
	return &NacosSource[T]{
		hub:        hub,
		dataID:     dataID,
		format:     format,
		PushSource: source.NewPushSource(*new(T), "nacos:"+hub.group+"/"+dataID),
	}
}

// Init installs the change listener (the gs bean lifecycle hook). The listener
// ctx carries the group/dataId fields once, so every delivery apply handles
// logs with them.
func (s *NacosSource[T]) Init() error {
	ctx := log.RootFields(
		log.String("source", "nacos"),
		log.String("group", s.hub.group),
		log.String("data_id", s.dataID),
	)
	return s.hub.cli.ListenConfig(ctx, vo.ConfigParam{
		DataId: s.dataID,
		Group:  s.hub.group,
		OnChange: func(namespace, group, dataId, data string) {
			if data != s.doc { // nacos may re-push on reconnect
				s.apply(ctx, data)
			}
		},
	})
}

// Close removes the listener. The client belongs to the hub and is closed
// there, after every source has been destroyed. Implements the optional-close
// contract the root's center probes for on Destroy.
func (s *NacosSource[T]) Close() error {
	return s.hub.cli.CancelListenConfig(log.RootFields(), vo.ConfigParam{DataId: s.dataID, Group: s.hub.group})
}

// apply parses one delivered document and, when the rules actually changed,
// pushes it. The caller drops byte-equal re-deliveries; bad values push
// nothing. The listener ctx already carries the group/dataId fields; the
// delivery only mints its trace_id on top — one delivery is one path, and it
// continues into the center that applies it, so the trace_id is the one both
// lines carry.
func (s *NacosSource[T]) apply(ctx context.Context, data string) {
	cfg, err := source.Parse[T](s.dataID, []byte(data), s.format)
	if err != nil {
		log.Error(ctx, starterTag, err, "governance nacos source published an invalid document (keeping last good config)",
			log.String("trace_id", randutil.Hex(16)))
		return
	}
	s.doc = data
	if reflect.DeepEqual(s.Snapshot().Value, cfg) {
		return
	}
	s.Push(ctx, source.Snapshot[T]{
		Value:   cfg,
		Version: source.ContentVersion([]byte(data)),
	})
}
