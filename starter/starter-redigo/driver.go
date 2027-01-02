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
	"crypto/tls"
	"net"
	"time"

	"github.com/gomodule/redigo/redis"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to create a Redis client (a connection pool) —
// THE extension point for customizing pool assembly. It is a CONTAINER BEAN: the
// starter registers the bundled [DefaultDriver] unconditionally, and a company
// or umbrella starter may contribute its own Driver bean (exported via
// [go-spring.org/spring/gs.As]) — the entry's ${driver} key decides which one a
// pool is built through. Because a custom driver is a bean, it may inject the
// configuration/beans it needs — e.g. company config bound from a properties
// file at wiring time, which an init-time seam could not see.
//
// Every pool under ${spring.redis} is built through the Driver bean its
// ${driver} key selects, and per-instance differences are expressed through
// [Config]. When several Driver beans coexist, each entry selects one by name
// via its ${driver} key (spring.redis.<name>.driver = <bean-name>); the key may
// stay empty only while the bundled [DefaultDriver] is the sole Driver bean —
// once the application contributes its own, leaving it empty is an ambiguity
// error that names the candidates — and naming a missing bean fails startup.
//
// The driver owns the FULL assembly and returns the family's *gredis.Client,
// fully assembled — identity (the service label), the resilience executor, the
// endpoint-selection binding and the redigo pool are all live on return. The
// bundled [DefaultDriver] is the one-shot standard assembly (raw dial +
// discovery/TLS + governance + observer). Two customization shapes:
//
//   - ADD to the default: call [DefaultDriver.CreateClient] (or embed
//     DefaultDriver), then customize the returned Client via the public API
//     (e.g. [gredis.Client.Use]).
//   - REPLACE: build the Client entirely your own way and return it through
//     [gredis.NewClient]; you own what the standard assembly would have done —
//     including its [gredis.ClientConfig.Picker], which [gredis.Client.Probe]
//     requires — and any teardown of resources you built.
//
// runtime is the container's runtime — the family's one injection
// point — carrying resilience, fault, loadbalance and the discovery directory.
// The assembly applies it while it builds, so nothing patches the client
// afterwards. It is one object rather than a parameter per capability so this
// interface — which every company driver implements — stays stable as
// capabilities are added; a driver that has no use for one of its facilities
// simply ignores it. A hand-built client (an example, a test) must supply a
// runtime holding a [resilience.Manager]; a nil one is a construction error.
//
// name is the config entry's key (spring.redis.<name>), passed as an argument rather
// than carried on Config — Config stays a pure projection of the entry's
// properties, and the instance name is the map key, not a value in it. Every
// Driver constructor in this project takes it whether or not a given
// implementation uses it, so a custom driver always has the instance's
// identity at hand. name is OPAQUE to the driver: use it for logs, errors and
// labels, and pass it down to what it builds — but never branch on it.
// Per-instance differences belong in [Config]; picking another implementation
// belongs to the entry's ${driver} key.
type Driver interface {
	CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*gredis.Client, error)
}

// DefaultDriver is the default implementation of the Driver interface.
type DefaultDriver struct{}

// CreateClient creates a new Redis pool based on the provided configuration.
//
// When in-process discovery applies (a service name is set and the process is
// not in mesh mode), the address is not config.Addr but whatever the runtime's
// governed chain picks: [outbound.Runtime.DiscoveryChain] resolves the
// backend config.Discovery names, registers the chain under the instance's label,
// and keeps the endpoint set fresh through the backend's watch. Every new
// connection dials a live endpoint; combined with the pool block's MaxLifetime,
// pooled connections recycle onto updated addresses without rebuilding the
// pool. When config.ServiceName is empty (or mesh mode owns addressing), this is a
// plain Addr dial.
//
// The entry's ${discovery} label rides on the config (config.Discovery): the
// runtime resolves it, failing construction when an entry routes by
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
func (DefaultDriver) CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*gredis.Client, error) {
	serviceLabel := label.ServiceLabel("redigo", config.ServiceName, config.Addr)
	tlsConfig, err := config.TLS.BuildClient()
	if err != nil {
		return nil, errutil.Explain(err, "redis: build TLS")
	}

	// Addressing rides the chain, the same seam whether the addresses are
	// dynamic or static: with discovery in effect a governed chain is
	// registered under the service
	// label — every ROUND of a call picks its endpoint, a retry re-picks
	// excluding the peers the call already failed against, and outlier
	// suspension applies. Otherwise a static pool over the configured Addr
	// (the fixed set never suspends, but rounds and failover exclusion still
	// shape the call; mesh mode takes the static arm — the sidecar owns
	// discovery+LB).
	var picker loadbalance.Picker
	if runtime.UsesDiscovery(config.ServiceName) {
		lb, err := runtime.DiscoveryChain(ctx, "redigo", config.Discovery, config.ServiceName, config.Scheme)
		if err != nil {
			return nil, err
		}
		picker = lb
	} else {
		// The static arm has nothing to dial without an addr: service-name is
		// deliberately ignored here (mesh mode) or absent, so an empty addr
		// would otherwise surface as a cryptic "missing address" on the first
		// command. Fail at construction with the standard wording.
		if err := errutil.RequireField("redigo", "addr", config.Addr); err != nil {
			return nil, err
		}
		sp, err := loadbalance.NewStaticPool(serviceLabel, config.Addr)
		if err != nil {
			return nil, errutil.Explain(err, "redigo: fixed-address pool")
		}
		picker = sp
	}

	cpool, err := connpool.NewPool(connpool.PoolConfig[redisConn]{
		Dial:        dialRaw(config, tlsConfig),
		CloseConn:   func(d redisConn) error { return d.conn.Close() },
		MaxActive:   config.Pool.MaxActive,
		MaxIdle:     config.Pool.MaxIdle,
		MaxLifetime: config.Pool.MaxLifetime,
		// A connection the server closed while idle (Redis `timeout`, a
		// restart) would otherwise fail the caller's first command after the
		// idle window. A PING on borrow, only once the connection has sat idle
		// past the pool's validate-after, keeps that failure out of the call
		// path without a background keepalive goroutine.
		Validate: func(vctx context.Context, d redisConn) error {
			d.raw.applyWriteDeadline(vctx)
			rc, ok := d.conn.(redis.ConnWithContext)
			if !ok {
				return errutil.Explain(nil, "redigo: connection %T does not support ConnWithContext", d.conn)
			}
			_, err := rc.DoContext(vctx, "PING")
			return err
		},
	})
	if err != nil {
		return nil, err
	}
	term := &terminal{cpool: cpool, maxBatch: config.MaxBatchSize}
	return gredis.NewClient(runtime, gredis.ClientConfig{
		System:       "redigo",
		Service:      serviceLabel,
		Picker:       picker,
		Pool:         config.Pool,
		RetryWrites:  config.RetryWrites,
		TimeoutRetry: config.TimeoutRetry,
	}, term), nil
}

// dialRaw builds the pool's dial function: TLS, credentials, timeouts and the
// SELECT of the configured logical DB. It dials exactly the address it is
// handed — the chain's addressing stage chose it — and its failure returns
// marked as a connect error by the connpool, where the chain's settlement
// reads it.
//
// The TCP connection is dialed through [redis.DialContextFunc] so the driver
// owns the net.Conn beneath redigo: that is the only place a round's deadline
// can be imposed on writes, which redigo would otherwise bound by its static
// write timeout alone.
func dialRaw(c Config, tlsConfig *tls.Config) func(ctx context.Context, addr string) (redisConn, error) {
	// No static dial timeout: a governed round always puts its connect budget
	// on the ctx (the pool wraps it before calling Dial), so the dialer relies
	// on that deadline rather than on a second static bound.
	nd := &net.Dialer{KeepAlive: 5 * time.Minute}
	return func(ctx context.Context, addr string) (redisConn, error) {
		var raw *netConn
		opts := []redis.DialOption{
			redis.DialPassword(c.Password),
			// DialDatabase runs the SELECT inside DialContext, on the caller's
			// ctx (DoContext), so the governed budget covers it too.
			redis.DialDatabase(c.DB),
			// Connect has no static timeout: the dialer below dials on the
			// context it is handed, and a governed round's ConnectTimeout is on
			// it. The socket legs ARE written out as the transport-side floor —
			// redigo ships no default of its own (a zero read timeout reads
			// unbounded), and the round deadline caps them further through
			// [netConn].
			redis.DialReadTimeout(3 * time.Second),
			redis.DialWriteTimeout(3 * time.Second),
			// Own the transport: redigo calls this for the TCP connect, then
			// layers TLS on top of the returned conn, so the wrapper sees (and
			// caps) every deadline change on both plain and TLS connections.
			redis.DialContextFunc(func(ctx context.Context, network, addr string) (net.Conn, error) {
				conn, err := nd.DialContext(ctx, network, addr)
				if err != nil {
					return nil, err
				}
				raw = &netConn{Conn: conn}
				// Establishment is the socket, the TLS handshake and redigo's
				// AUTH/SELECT — all of it must fit the round's budget. Cap the
				// write side, and pin the read side to the absolute ctx deadline
				// for the handshake (redigo bounds handshake reads with its own
				// timer only; the first real command installs its own deadline).
				raw.applyWriteDeadline(ctx)
				if dl, ok := ctx.Deadline(); ok {
					if err := conn.SetReadDeadline(dl); err != nil {
						_ = conn.Close()
						return nil, err
					}
				}
				return raw, nil
			}),
		}
		if c.Username != "" {
			opts = append(opts, redis.DialUsername(c.Username))
		}
		if tlsConfig != nil {
			opts = append(opts,
				redis.DialUseTLS(true),
				redis.DialTLSConfig(tlsConfig), // carries ServerName and skip-verify
			)
			// redigo's TLS handshake runs on its OWN timer and does not read
			// the dial ctx; align that timer with the round's remaining budget
			// so a hung handshake cannot outlive the governed connect budget.
			if dl, ok := ctx.Deadline(); ok {
				if remain := time.Until(dl); remain > 0 {
					opts = append(opts, redis.DialTLSHandshakeTimeout(remain))
				}
			}
		}
		conn, err := redis.DialContext(ctx, "tcp", addr, opts...)
		if err != nil {
			return redisConn{}, err
		}
		return redisConn{conn: conn, raw: raw}, nil
	}
}
