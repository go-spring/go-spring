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

package StarterRedigo

import (
	"context"

	"github.com/gomodule/redigo/redis"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to create a Redis client (a connection pool) —
// THE extension point for customizing pool assembly. It is an OPTIONAL CONTAINER
// BEAN: a company or umbrella starter may provide its own Driver bean (exported
// via [go-spring.org/spring/gs.As]); when none is present, starter-redigo falls
// back to the bundled [DefaultDriver] inside pool assembly. Because a custom
// driver is a bean, it may inject the configuration/beans it needs — e.g.
// company config bound from a properties file at wiring time, which an
// init-time seam could not see.
//
// At most one Driver bean is expected per process by default: every pool under
// ${spring.redigo} is built through it, and per-instance differences are
// expressed through [Config]. When several Driver beans coexist, each entry
// selects one by name via its ${driver} key (spring.redigo.instances.<name>.driver =
// <bean-name>); the key is empty for the by-type default and naming a missing
// bean fails startup.
//
// The driver owns the FULL assembly and returns the starter's wrapped [Client]
// (embeds the concrete *redis.Pool), fully assembled — identity (the service
// label), the resilience executor, the endpoint-selection binding and the
// instrumented Dial wrap are all live on return. The bundled DefaultDriver
// simply delegates to [NewClient] — the one-shot standard assembly (raw dial +
// discovery/TLS + governance + observer + instrumented dial). Two customization
// shapes:
//
//   - ADD to the default: call [NewClient] (or embed DefaultDriver), then
//     customize the returned Client via the public API (e.g.
//     [Client.Use]).
//   - REPLACE: build and assemble the Client entirely your own way — you still
//     return it through [NewClient]; you simply own what the standard assembly
//     would have done, including any teardown of resources you built.
//
// center is the container's runtime — the family's one injection
// point — carrying resilience, fault, loadbalance and the discovery directory.
// [NewClient] applies it while it builds, so nothing patches the pool afterwards.
// It is one object rather than a parameter per capability so this interface —
// which every company driver implements — stays stable as capabilities are
// added; a driver that has no use for one of its facilities simply ignores it.
// A hand-built pool (an example, a test) must supply a center holding a
// [resilience.Manager]; a nil center is a construction error.
type Driver interface {
	CreateClient(ctx context.Context, c Config, runtime *governance.Runtime) (*gredis.Client, error)
}

// DefaultDriver is the default implementation of the Driver interface.
type DefaultDriver struct{}

// CreateClient creates a new Redis pool based on the provided configuration.
//
// When in-process discovery applies (a service name is set and the process is not in mesh mode), the address is
// resolved through the discovery backend (center.Directory.Get(c.Discovery))
// instead of c.Addr: a discovery loader keeps the endpoint set fresh via the
// backend's watch and the pool dials a live instance (Pick) for each new
// connection. Combined with the pool block's MaxLifetime, pooled connections recycle onto
// updated addresses without rebuilding the pool. When c.ServiceName is empty
// this is a plain Addr dial, unchanged from before.
//
// The entry's ${discovery} label rides on the config (c.Discovery, already
// carrying the family default): the driver resolves it against
// center.Directory itself, failing construction when an entry routes by
// service-name and the label names no bean.
//
// In mesh mode discovery is skipped entirely (the runtime reports in-process discovery as off): a sidecar owns
// discovery+LB, so the pool connects straight to the configured static Addr
// (the service's stable DNS address).
//
// The assembly itself lives here: the service label scopes limiter/breaker
// state AND endpoint selection to this Redis instance (not per command),
// falling back across the address fields via [label.ServiceLabel];
// the endpoint selection and per-endpoint pool are built inline below; and
// the family client over them is what the driver returns, COMPLETE — identity,
// governance, observation — so nothing reaches into it afterwards. A runtime
// without a [resilience.Manager] is a construction error (ExecutorFor
// panics), never a bare client.
func (DefaultDriver) CreateClient(ctx context.Context, c Config, runtime *governance.Runtime) (*gredis.Client, error) {
	serviceLabel := label.ServiceLabel("redigo", c.ServiceName, c.Addr)
	tlsConfig, err := c.TLS.BuildClient()
	if err != nil {
		return nil, errutil.Explain(err, "redis: build TLS")
	}

	// Addressing rides the chain, the same seam whether the addresses are
	// dynamic or static (see starter-go-redis, which pinned the shape): with
	// discovery in effect a governed chain is registered under the service
	// label — every ROUND of a call picks its endpoint, a retry re-picks
	// excluding the peers the call already failed against, and outlier
	// suspension applies. Otherwise a static pool over the configured Addr
	// (the fixed set never suspends, but rounds and failover exclusion still
	// shape the call; mesh mode takes the static arm — the sidecar owns
	// discovery+LB).
	var picker loadbalance.Picker
	if runtime.UsesDiscovery(c.ServiceName) {
		lb, err := runtime.DiscoveryChain(ctx, "redigo", c.Discovery, c.ServiceName, c.Scheme)
		if err != nil {
			return nil, err
		}
		picker = lb
	} else {
		sp, err := loadbalance.NewStaticPool(serviceLabel, c.Addr)
		if err != nil {
			return nil, errutil.Explain(err, "redigo: fixed-address pool")
		}
		picker = sp
	}

	cpool, err := connpool.NewPool(connpool.PoolConfig[redis.Conn]{
		Dial:           dialRaw(c, tlsConfig),
		CloseConn:      func(rc redis.Conn) error { return rc.Close() },
		MaxActive:      c.Pool.MaxActive,
		MaxIdle:        c.Pool.MaxIdle,
		IdleTimeout:    c.Pool.MaxLifetime,
		DialTimeout:    c.Pool.DialTimeout,
		AcquireTimeout: c.Pool.DialTimeout,
	})
	if err != nil {
		return nil, err
	}
	term := &terminal{cpool: cpool}
	return gredis.NewClient(runtime, gredis.ClientConfig{
		System:       "redigo",
		Service:      serviceLabel,
		Picker:       picker,
		Pool:         c.Pool,
		TimeoutRetry: c.TimeoutRetry,
	}, term), nil
}
