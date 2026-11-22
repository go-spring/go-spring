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

package StarterGoRedis

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/redis/go-redis/v9"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	balancer "go-spring.org/cloud/loadbalance"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to create a single/sentinel Redis client. It is
// an OVERRIDABLE CONTAINER BEAN: the starter registers the bundled
// [DefaultDriver] as the default bean (gs.OnMissingBean), and a company or
// umbrella starter may contribute its own Driver bean (its constructor returns
// StarterGoRedis.Driver) to take precedence. A custom driver is a bean, so it
// may inject the configuration/beans it needs — e.g. company config bound from
// a properties file at wiring time.
//
// At most one Driver bean is expected per process. Because single-Driver-bean
// selection is process-wide, every ${spring.go-redis} instance is built through
// it regardless of Mode; a service that also uses cluster mode must provide a
// Driver that implements [ClusterDriver] too.
//
// CreateClient returns the module's exported [Client] — the wrapper apps inject
// — not a raw *redis.Client, so a driver takes part in the type the rest of the
// ecosystem sees and future wrapper capabilities are reachable from it. It
// returns the client COMPLETE: the driver builds the raw client, then hands it
// (with the endpoint-selection chain it built, if any, and center) to
// [NewClient], which fixes the identity, starts the pool-metrics sampler +
// declaration layers, and applies the governance executor. Nothing reaches into
// the client afterwards.
//
// center is the container's runtime — the family's one injection
// point — carrying resilience, fault, loadbalance and the discovery directory.
// A discovery-routed driver resolves the backend its entry's ${discovery} label
// names from center.Directory and builds its [loadbalance.Chain] over the
// resolver — which registers the chain under the service's governance label, so
// the strategy and outlier suspension apply from the first dial and are rebuilt
// when a rule moves them — then passes the chain, along with center, to
// [NewClient] and forgets about it. It is one object rather than a parameter per
// capability so this interface — which every company driver implements — stays
// stable as capabilities are added.
//
// The entry's ${discovery} label rides on the config (c.Discovery, already
// carrying the family default): the driver resolves it against
// center.Directory itself, failing construction when an entry routes by
// service-name and the label names no bean.
type Driver interface {
	CreateClient(ctx context.Context, c Config, runtime *governance.Runtime) (*gredis.Client, error)
}

// DefaultDriver is the default implementation of the Driver interface.
type DefaultDriver struct{}

var _ Driver = DefaultDriver{}

// CreateClient creates a single-node Redis client: when c.ServiceName is set the address is resolved through the
// discovery backend (center.Directory.Get(c.Discovery)) instead of c.Addr: a
// Resolver keeps the endpoint set fresh and the client dials a live
// instance on each new connection. Combined with c.ConnMaxLifetime, connections
// recycle onto updated addresses without rebuilding the client. When
// c.ServiceName is empty this is a plain Addr dial.
//
// A pick pool is built for every entry — governed for a
// discovery-routed one, static over the configured Addr otherwise (see
// [loadbalance.NewStaticPool]) — and handed to [NewClient], which binds it
// through the center. See the [Driver] interface for the contract.
func (DefaultDriver) CreateClient(ctx context.Context, c Config, runtime *governance.Runtime) (*gredis.Client, error) {
	tlsConfig, err := c.TLS.BuildClient()
	if err != nil {
		return nil, errutil.Explain(err, "redis: build TLS")
	}

	opts := &redis.Options{
		Addr:            c.Addr,
		Password:        c.Password,
		DB:              c.DB,
		Username:        c.Username,
		PoolSize:        c.Pool.MaxActive,
		MaxIdleConns:    c.Pool.MaxIdle,
		ConnMaxLifetime: c.Pool.MaxLifetime,
		DialTimeout:     c.Pool.DialTimeout,
		TLSConfig:       tlsConfig,
		// The three legs below are NOT configurable: the driver's defaults,
		// written out so what the instance runs on is readable here. They are
		// the transport-side floor — a governed call's ctx deadline overrides
		// them, so they only bound a call every policy layer stayed silent on.
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
		PoolTimeout:  4 * time.Second, // the driver's default: read-timeout + 1s
		// Pinned to 0, NOT the driver's default of 3: a driver-side retry
		// would multiply with the governance retry (which is the ONLY retry)
		// and re-send non-idempotent commands. The redirects this knob also
		// follows only exist in cluster mode, which this starter does not run.
		MaxRetries: 0,
	}

	// Single mode selects its endpoint through the SAME machinery whether the
	// addresses are dynamic or static — only who owns the set differs:
	//
	//   dynamic  a governed [loadbalance.Chain]: the discovery backend keeps the
	//            set fresh, the governance selection (strategy, outlier
	//            suspension) applies and is rebuilt when a rule moves it.
	//   static   a [loadbalance.Pool] over the configured Addr (see
	//            [loadbalance.NewStaticPool]): the set is the configuration's,
	//            fixed for the client's life, and nothing suspends — ejection
	//            presupposes a recovery channel a fixed set does not have.
	//
	// Both surface as one [loadbalance.Picker], so the dialer below is built
	// once for either. Mesh mode takes the static arm: the sidecar owns
	// discovery and load balancing, so this entry dials its stable Addr and
	// in-process selection would balance twice.
	var picker loadbalance.Picker
	if runtime.UsesDiscovery(c.ServiceName) {
		// The label rides on the config (c.Discovery, already carrying the
		// family default); the whole "backend → resolver → governed chain"
		// sequence — including failing at construction when the label names no
		// bean — is [Runtime.DiscoveryChain].
		lbChain, err := runtime.DiscoveryChain(ctx, "redis", c.Discovery, c.ServiceName, c.Scheme)
		if err != nil {
			return nil, err
		}
		picker = lbChain
	} else {
		p, err := loadbalance.NewStaticPool(serviceLabel(c), c.Addr)
		if err != nil {
			return nil, errutil.Explain(err, "redis: static pool for %q", c.Addr)
		}
		picker = p
	}
	nd := &net.Dialer{Timeout: c.Pool.DialTimeout}
	opts.Dialer = func(ctx context.Context, network, _ string) (net.Conn, error) {
		// The chain's addressing stage stages the peer it picked on the ctx
		// (one pick per round, excluded peers avoided); dial exactly that. The
		// chain settles the outcome — the dial only marks a failure as a
		// connect error so the settlement reads it as the strong evidence it
		// is. A dial with no staged addr (a warm-up outside any governed call)
		// picks for itself and settles for itself.
		if addr, ok := connpool.DialAddrFrom(ctx); ok {
			// Keep the context the dial handed us, before this hook adds the
			// round's budget: if it ends, the failure is not attributable —
			// and ambiguity resolves against blaming the peer.
			parent := ctx
			// The governance connection budget tightens the dial when the round
			// staged one; the static DialTimeout above stays the cap for dials
			// outside any governed call.
			if rd, ok := chain.RoundFrom(ctx); ok && rd.ConnectTimeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, rd.ConnectTimeout)
				defer cancel()
			}
			conn, derr := nd.DialContext(ctx, network, addr)
			if derr != nil {
				// A dial cut off by the context this hook was handed is not
				// connect evidence: the peer was never given a chance to
				// refuse. The vendor pool's own dial budget may live on that
				// context too, so ambiguity resolves against blaming the peer.
				if parent.Err() != nil {
					return nil, fmt.Errorf("%w: %w", parent.Err(), derr)
				}
				return nil, chain.ConnectError(derr)
			}
			return conn, nil
		}
		pick, err := picker.Pick(ctx, balancer.PickInfo{}, nil)
		if err != nil {
			return nil, err
		}
		conn, derr := nd.DialContext(ctx, network, pick.Endpoint.Addr)
		pick.Complete(ctx, derr)
		return conn, derr
	}
	// The assembly this starter adds over the raw client: the pool-metrics
	// callback (metrics off disables the signal) and the family client —
	// identity (service label), governance (executor over the picker),
	// observation — returned COMPLETE, so nothing reaches into it
	// afterwards.
	raw := redis.NewClient(opts)
	term := &terminal{raw: raw, maxActive: opts.PoolSize, maxIdle: opts.MaxIdleConns}
	return gredis.NewClient(runtime, gredis.ClientConfig{
		System:       "redis",
		Service:      serviceLabel(c),
		Picker:       picker,
		Pool:         c.Pool,
		TimeoutRetry: c.TimeoutRetry,
	}, term), nil
}

// serviceLabel derives a stable, human-readable resilience service key for a
// client, so limiter and breaker state is scoped per Redis instance rather than
// per command. It falls back across the mode-specific address fields via the
// shared [label.ServiceLabel] helper; unlike a memcached entry (whose label
// has no address to fall back on and so needs the instance name), a redis entry
// always carries an address or a service name, so the fallback chain needs no
// instances-map key.
func serviceLabel(c Config) string {
	return label.ServiceLabel("redis", c.ServiceName, c.Addr)
}
