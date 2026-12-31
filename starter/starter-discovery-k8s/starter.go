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

// Package StarterDiscoveryK8s integrates Kubernetes-native service discovery
// into Go-Spring's client-side discovery abstraction (cloud/discovery).
//
// Inside a cluster the platform already registers every Pod behind a Service,
// so an application should discover peers through that platform capability
// rather than stand up a second external discovery center (Nacos/Consul). This starter
// registers one or more discovery.Discovery backends — selected by name from a
// client starter's `discovery:` field — that resolve a Kubernetes Service name
// to the set of live Pod endpoints.
//
// Two modes are offered (see README):
//
//   - dns: resolves a headless Service's DNS SRV/A records. Zero extra
//     dependency, no RBAC, but DNS caching slows change propagation and there
//     is no per-endpoint metadata.
//   - endpointslice: watches the target Service's EndpointSlices through a
//     client-go informer. Real-time and carries Pod metadata (zone, ready
//     state), at the cost of a client-go dependency and get/list/watch RBAC on
//     endpointslices.
package StarterDiscoveryK8s

import (
	"context"

	"go-spring.org/cloud/discovery"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("discovery-k8s",
		starter.Kind("discovery"),
		starter.Claims("${spring.discovery}", "k8s"),
		starter.Config[Config](),
	)
	// One NAMED bean per spring.discovery.<name>.backend=k8s entry.
	// conf.BindByBackend binds only the entries whose `backend` is k8s, so
	// another backend's entry is never validated against this schema; one name
	// is one entry, so names cannot collide across backends. The bean is named
	// by the instance alone, the label a client starter cites to pick this
	// backend (the container is the discovery directory — a backend is
	// constructed at injection time, only when something cites it, and its
	// background resources are released by the bean destructor on shutdown).
	gs.Module(gs.OnProperty("spring.discovery"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.discovery}", "k8s")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			if !c.Enabled {
				continue
			}
			r.Provide(newBackendBean, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(2, gs.ValueArg(name)),
			).Name(name).
				As[discovery.Discovery]().As[gs.PreStopper]().
				Destroy((*Backend).Close)
		}
		return nil
	})
}

var (
	// starterTag identifies logs emitted by the k8s discovery starter. It is a
	// user-facing config key — USAGE documents tuning this starter's logging via
	// `logger.<name>.tag=_app_discovery_k8s`.
	starterTag = log.RegisterAppTag("discovery_k8s", "")
)

// obsSystem is this backend's value for the discovery instrumentation's
// "system" attribute (starter/DESIGN.md §3), so one dashboard can compare
// discovery backends. This backend reports the READ side only: it has no
// registry, so it emits no RegisterAttempt / DeregisterAttempt / WeightChange.
const obsSystem = "k8s"

// Backend is the concrete discovery bean: the entry's mode implementation
// (DNS or EndpointSlice discovery), exported as discovery.Discovery at
// registration. The implementation stays reachable through the open field.
type Backend struct {
	discovery.Discovery
	obs   discovery.Observer
	close func() error
}

// Close releases the backend's background resources: the endpointslice
// mode's watchers. The DNS mode holds none.
func (b *Backend) Close() error {
	return errutil.Explain(b.close(), "discovery-k8s: close backend")
}

// PreStop drops this entry's gauge callbacks before any server stops: the
// entry owns them, so nothing of it may keep reporting once the process is on
// its way down.
func (b *Backend) PreStop(ctx context.Context) {
	_ = b.obs.Close()
}

// newBackendBean builds the discovery backend for c. It runs at injection
// time, so an invalid mode or an unreachable API server fails startup.
func newBackendBean(ctx context.Context, c Config, name string, discFactory discovery.ObserverFactory) (*Backend, error) {
	log.Debug(ctx, starterTag, "creating k8s discovery backend", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("namespace", c.Namespace)}
	})
	d, obs, closeFn, err := newBackend(ctx, c, name, discFactory)
	if err != nil {
		return nil, errutil.Explain(err, "discovery-k8s: build backend")
	}
	return &Backend{Discovery: d, obs: obs, close: closeFn}, nil
}
