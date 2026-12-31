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

// Package StarterIoTDB provides an Apache IoTDB client on top of
// github.com/apache/iotdb-client-go/v2. Blank-importing this package registers,
// per entry under the "spring.iotdb" prefix, a *Client bean named after the
// entry and, unless "health" is false, a health.Indicator bean named
// "iotdb:<name>".
//
// [Config] is the per-entry block: "model" selects the table or the tree data
// model ("table" by default); the address comes from "host" plus "port", from
// "node-urls", or from "service-name" through service discovery. The rest
// covers credentials, "database", "fetch-size", "time-zone",
// "connect-retry-max", the "pool" block ([PoolSettings]), the "tls" block,
// "ping" / "ping-timeout", "health", "retry-writes" and the embedded
// timeout/retry baseline. An entry's "driver" key names the [Driver] bean that
// assembles the client; the bundled [DefaultDriver] is registered
// unconditionally, and "spring.iotdb.default-driver" is the family-level
// default for that key.
//
// One *Client type serves both models: the driver builds the model's native
// session pool and [Client] exposes the operations they share, [Client.Insert],
// [Client.Exec] and [Client.Query], each a governed call that borrows a session
// from the pool. [NewTableClient] and [NewTreeClient] wrap a pool a custom
// [Driver] built itself. Writes are not retried unless "retry-writes" is set.
// Construction requires an *outbound.Runtime.
package StarterIoTDB

import (
	"context"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("iotdb",
		starter.Kind("iotdb"),
		starter.Claims("${spring.iotdb}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver
	// is never nil. Which Driver an instance uses is the config's call: an
	// application that contributes its own names it in the entry's ${driver}
	// key; nothing is displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")

	// Register one IoTDB client per entry under "${spring.iotdb}". Both models
	// share the same config family and bean type; Config.Model selects the
	// session pool inside the driver. The prefix names the implementation, so
	// every key is an instance except the family-level `default-driver`, which
	// is hidden from the binder through a Storage view and reaches the entries
	// as the `driver` tag's default.
	gs.Module(gs.OnProperty("spring.iotdb"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		p = flatten.WithoutMapKeys(p, "spring.iotdb", []string{"default-driver"})
		return conf.BindEach(p, "${spring.iotdb}", func(name string, c Config) error {
			r.Provide(newClient, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
			).Name(name).Destroy((*Client).Close)

			// Contribute a health indicator for this instance. Skipped when
			// c.Health is false.
			if c.Health {
				r.Provide(func(w *Client) *health.Indicator {
					return &health.Indicator{Name: "iotdb:" + name, Probe: func(ctx context.Context) error {
						return HealthCheck(ctx, w)
					}}
				}, gs.TagArg(name)).Name("iotdb:" + name)
			}
			return nil
		})
	})
}

// newClient builds the client through the selected Driver and, when c.Ping is
// set, probes it once so that misconfiguration or an unreachable server fails
// startup. The probe is off by default so a server that is not up yet does not
// block startup.
func newClient(ctx context.Context, name string, c Config, d Driver, runtime *outbound.Runtime) (*Client, error) {
	address := clientTarget(c, runtime)
	if runtime != nil && runtime.UsesDiscovery(c.ServiceName) && (c.Host != "" || len(c.NodeURLs) > 0) {
		log.Warn(ctx, log.TagAppDef, "iotdb: host/node-urls is ignored for an instance with a service-name: RPC endpoints are resolved via service discovery",
			log.String("instance", name),
			log.String("service_name", c.ServiceName))
	}
	log.Debug(ctx, log.TagAppDef, "creating iotdb client", func() []log.Field {
		return []log.Field{
			log.String("instance", name),
			log.String("model", c.Model),
			log.String("address", address),
		}
	})

	cl, err := d.CreateClient(ctx, name, c, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "iotdb create client failed", log.String("address", address))
		return nil, errutil.Explain(err, "failed to create iotdb client")
	}
	if c.Ping {
		pctx, cancel := context.WithTimeout(ctx, c.PingTimeout)
		defer cancel()
		if err := HealthCheck(pctx, cl); err != nil {
			log.Error(ctx, log.TagAppDef, err, "iotdb: startup probe failed", log.String("address", address))
			_ = cl.Close()
			return nil, errutil.Explain(err, "failed to reach iotdb at %s", address)
		}
	}
	log.Info(ctx, log.TagAppDef, "create iotdb client success",
		log.String("instance", name),
		log.String("model", c.Model),
		log.String("address", address))
	return cl, nil
}

// clientTarget names what the client talks to for logs and errors: the
// resolved service when in-process discovery owns the endpoints, the configured
// address otherwise.
func clientTarget(c Config, runtime *outbound.Runtime) string {
	if runtime != nil && runtime.UsesDiscovery(c.ServiceName) {
		return "service " + c.ServiceName
	}
	return serviceAddress(c)
}
