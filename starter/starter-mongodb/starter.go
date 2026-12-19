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

package StarterMongoDB

import (
	"context"
	"net"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("mongodb",
		starter.Kind("mongodb"),
		starter.Claims("${spring.mongodb}", ""),
		starter.Config[Config](),
	)
	// Register one MongoDB client per entry under "${spring.mongodb}". The
	// prefix names the implementation, so every entry is an instance and no
	// `backend` discriminator is needed. A gs.Module (rather than gs.Group) is
	// used so each instance's *Client bean can be paired with a health.Indicator
	// registered under the same name — and to attach the file:line of this
	// registration to the bean for diagnostics.
	gs.Module(gs.OnProperty("spring.mongodb"), func(r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.mongodb}", func(name string, c Config) error {
			// The wrapper bean owns the governance executor: newClient builds
			// it and Destroy tears it down, so there is no Init hook. The
			// entry's ${discovery} label is bound directly on the config (there
			// is no family-wide fallback) and resolved against the center's
			// discovery directory. The runtime is the family's sole injection
			// point (see the per-arg note below).
			r.Provide(newClient,
				gs.IndexArg(1, gs.ValueArg(c)),
				// The runtime is the family's sole injection point: it hands
				// out the resilience/fault/loadbalance authorities.
			).Name(name).Destroy((*Client).Destroy)

			// Contribute a health indicator for this instance, injecting the
			// client just registered above by name. The probe goes straight to
			// the wrapper's raw client. Skipped when c.Health is false.
			if c.Health {
				r.Provide(func(w *Client) *health.Indicator {
					return &health.Indicator{Name: "mongo:" + name, Probe: func(ctx context.Context) error {
						return HealthCheck(ctx, w)
					}}
				}, gs.TagArg(name)).Name("mongo:" + name)
			}
			return nil
		})
	})
}

// newClient creates a new MongoDB client based on the provided configuration
// and wraps it in the governed [Client]. It is the client's builder: the
// driver options, the dialer (plain or discovery-backed) and the governance
// executor are all assembled here. When c.Ping is set the client is then
// pinged so that misconfiguration or an unreachable server fails fast at
// startup rather than on first use; the probe is off by default so a server
// that is not up yet does not block startup. There is no Init hook: the client
// is complete when this ctor returns.
//
// Governance is per command through the wrapper (see client.go); the dial
// layer carries endpoint selection only. When in-process discovery applies (a
// service name is set and the process is not in mesh mode), each new
// connection dials a live instance picked from the service's endpoint
// snapshot, so address changes take effect without rebuilding the client. In
// mesh mode a sidecar owns discovery+LB, so the URI hosts are dialed directly.
// When c.ServiceName is empty the URI hosts are dialed directly too.
//
// runtime is the bundle the container injects — the family's sole injection
// point. The resilience executor is read from it; its loadbalance authority
// additionally binds the dial-time pick chain this constructor builds.
func newClient(ctx *gs.ContextProvider, c Config, runtime *outbound.Runtime) (*Client, error) {
	log.Debug(ctx.Context, log.TagAppDef, "creating mongodb client", func() []log.Field {
		return []log.Field{
			log.String("uri", c.URI),
			log.String("service_name", c.ServiceName),
		}
	})

	// Resolve the entry's ${discovery} label against the center's directory. The
	// label is the entry's own (there is no family-wide fallback); a label that
	// names nothing reads a nil backend, which the assembly below rejects when
	// service-name routing is on.
	backend, _ := runtime.Directory.Get(c.Discovery)

	opts := options.Client().ApplyURI(c.URI)
	if c.ConnectTimeout > 0 {
		opts.SetConnectTimeout(c.ConnectTimeout)
	}
	if c.ServerSelectionTimeout > 0 {
		opts.SetServerSelectionTimeout(c.ServerSelectionTimeout)
	}
	if c.MaxPoolSize > 0 {
		opts.SetMaxPoolSize(c.MaxPoolSize)
	}
	opts.SetMinPoolSize(c.MinPoolSize)
	if c.MaxConnIdleTime > 0 {
		opts.SetMaxConnIdleTime(c.MaxConnIdleTime)
	}
	if c.Username != "" {
		opts.SetAuth(options.Credential{
			Username:      c.Username,
			Password:      c.Password,
			AuthSource:    c.AuthSource,
			AuthMechanism: c.AuthMechanism,
		})
	}
	tlsCfg, err := c.TLS.BuildClient()
	if err != nil {
		log.Error(ctx.Context, log.TagAppDef, err, "mongodb: build TLS failed",
			log.String("uri", c.URI),
			log.String("service_name", c.ServiceName))
		return nil, errutil.Explain(err, "mongodb: build TLS")
	}
	if tlsCfg != nil {
		opts.SetTLSConfig(tlsCfg)
	}

	// Mesh mode wins over a configured service-name: the sidecar owns
	// discovery+LB, so the URI hosts are dialed directly and no chain is built.
	var baseDial dialFunc
	var chain *loadbalance.Chain
	if runtime.UsesDiscovery(c.ServiceName) {
		chain, err = newPickChain(ctx.Context, c, backend, runtime.LoadBalance)
		if err != nil {
			log.Error(ctx.Context, log.TagAppDef, err, "mongodb: build discovery resolver failed",
				log.String("uri", c.URI),
				log.String("service_name", c.ServiceName))
			return nil, err
		}
	}
	if chain != nil {
		nd := &net.Dialer{Timeout: c.ConnectTimeout}
		// The discovery dialer ignores the URI address and picks a live
		// endpoint from the chain's CURRENT generation on each new connection.
		baseDial = func(ctx context.Context, network, _ string) (net.Conn, error) {
			pick, err := chain.Pick(ctx, balancer.PickInfo{}, nil)
			if err != nil {
				return nil, err
			}
			conn, derr := nd.DialContext(ctx, network, pick.Endpoint.Addr)
			// The dial outcome is the only signal this picker has; feeding it
			// makes outlier suspension evict an instance that keeps refusing
			// connections.
			pick.Complete(ctx, derr)
			return conn, derr
		}
	}
	if baseDial == nil {
		nd := &net.Dialer{Timeout: c.ConnectTimeout}
		baseDial = nd.DialContext
	}
	opts.SetDialer(&dialerWrapper{dial: baseDial})

	raw, err := mongo.Connect(opts)
	if err != nil {
		log.Error(ctx.Context, log.TagAppDef, err, "mongodb: connect failed",
			log.String("uri", c.URI),
			log.String("service_name", c.ServiceName))
		return nil, errutil.Explain(err, "mongodb: create client")
	}
	w := NewClient(raw, c, runtime)
	// Endpoint selection needs no binding step: newPickChain registered the
	// chain under the service's governance label as it built it, so one
	// client.loadbalance.services[N] rule drives its balancing strategy from
	// the first dial.

	// Fail fast: verify the server is reachable before handing out the client.
	// The probe is [HealthCheck], the single liveness implementation (a
	// connectivity check going straight to the raw client); on failure the
	// client just assembled is released, executor and connection together.
	// Off by default (c.Ping): a server that is not up yet must not block
	// startup, so this runs only when explicitly requested.
	if c.Ping {
		pingCtx, cancel := context.WithTimeout(ctx.Context, c.PingTimeout)
		defer cancel()
		if err := HealthCheck(pingCtx, w); err != nil {
			log.Error(ctx.Context, log.TagAppDef, err, "mongodb: ping failed",
				log.String("uri", c.URI),
				log.String("service_name", c.ServiceName))
			_ = w.Destroy()
			return nil, errutil.Explain(err, "mongodb: ping %s", c.URI)
		}
	}
	log.Info(ctx.Context, log.TagAppDef, "init mongodb client success",
		log.String("uri", c.URI),
		log.String("service_name", c.ServiceName))
	return w, nil
}

// HealthCheck reports whether the MongoDB client can reach the server. It is a
// thin readiness probe suitable for wiring into a health endpoint. The probe
// goes straight to the raw client on purpose: a readiness check must reflect
// the backend, not the rate limiter or the breaker.
func HealthCheck(ctx context.Context, client *Client) error {
	return client.raw.Ping(ctx, nil)
}

// dialFunc is the connection-establishing hook shape the mongo driver takes via
// options.Dialer — it matches net.Dialer.DialContext as well as the discovery
// dial closure the starter builds (pick a live endpoint from the current
// generation, then dial its Addr).
type dialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// dialerWrapper adapts a dialFunc to the driver's options.ContextDialer
// interface. The dialed address is taken as-is so the underlying function
// (which may itself ignore it in favor of a discovery-picked endpoint) decides
// the target.
type dialerWrapper struct {
	dial dialFunc
}

func (d *dialerWrapper) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return d.dial(ctx, network, address)
}
