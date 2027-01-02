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

// driver.go is the construction seam: the Driver interface and the bundled
// DefaultDriver, which turns a bound Config into the model-specific session
// pool and wraps it in a Client.

package StarterIoTDB

import (
	"context"
	"strconv"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/stdlib/errutil"
)

// Driver defines how to create an IoTDB client. It is a container bean: the
// starter registers the bundled [DefaultDriver] unconditionally, and an
// application may contribute its own Driver bean. The entry's ${driver} key
// selects which Driver builds that instance.
//
// CreateClient returns the module's exported [Client] — the wrapper
// applications inject — complete with its identity and governance. The name is
// the config entry's key (spring.iotdb.<name>); Config stays a pure projection
// of the entry's properties, so the instance name is passed separately. name
// is OPAQUE to the driver: use it for logs, errors and labels, and pass it
// down to what it builds — but never branch on it. Per-instance differences
// belong in [Config]; picking another implementation belongs to the entry's
// ${driver} key.
//
// A driver must NOT probe the backend. Construction is its whole job; the
// startup probe (Config.Ping) is the starter's lifecycle concern and runs in
// the bean constructor only after CreateClient has returned the complete
// client, so it observes a fully assembled identity and governance path.
type Driver interface {
	CreateClient(ctx context.Context, name string, c Config, runtime *outbound.Runtime) (*Client, error)
}

// DefaultDriver is the default implementation of [Driver].
type DefaultDriver struct{}

// CreateClient builds the session pool selected by c.Model and returns a
// Client over it. It does not open a connection; the pool connects when a
// session is first acquired. The startup probe, when configured with c.Ping,
// is the starter constructor's concern.
func (DefaultDriver) CreateClient(ctx context.Context, _ string, c Config, runtime *outbound.Runtime) (*Client, error) {
	if runtime == nil {
		return nil, errutil.Explain(nil, "iotdb: governance runtime is required")
	}
	// When in-process discovery owns the RPC endpoints, resolve the snapshot
	// once at construction and seed the native pool with it; the library owns
	// endpoint selection from there. Mesh mode ignores ServiceName and dials
	// the configured fixed address instead.
	if runtime.UsesDiscovery(c.ServiceName) {
		addrs, err := resolveAddresses(ctx, c, runtime)
		if err != nil {
			return nil, err
		}
		c.Host = ""
		c.NodeURLs = addrs
	} else if c.ServiceName != "" && c.Host == "" && len(c.NodeURLs) == 0 {
		return nil, errutil.Explain(nil, "iotdb: no address: mesh mode ignores service-name, so host/port or node-urls must be set")
	}
	poolConf, err := poolConfig(c)
	if err != nil {
		return nil, err
	}
	// connectionTimeout only reaches the standalone Session.Open path (TCP dial
	// and TLS handshake in the upstream library). The cluster path ignores it:
	// the upstream cluster session calls newTransport with a hardcoded 0, and
	// neither pool constructor accepts a budget for it. The OpenSession RPC
	// that follows the transport connect has no deadline on either path.
	connectionTimeout := durationToMillis(c.Pool.ConnectionTimeout)
	waitTimeout := durationToMillis(c.Pool.WaitTimeout)
	if c.Model == ModelTree {
		pool := client.NewSessionPool(poolConf, c.Pool.MaxActive, connectionTimeout, waitTimeout, c.Pool.Compression)
		return NewTreeClient(&pool, c, runtime)
	}
	pool := client.NewTableSessionPool(poolConf, c.Pool.MaxActive, connectionTimeout, waitTimeout, c.Pool.Compression)
	return NewTableClient(&pool, c, runtime)
}

// resolveAddresses resolves c.ServiceName through the discovery backend the
// entry cites and returns the current live endpoint snapshot as "host:port"
// RPC endpoints. The resolution is a single read at construction: it seeds the
// native pool; the client library owns endpoint selection from there.
func resolveAddresses(ctx context.Context, c Config, runtime *outbound.Runtime) ([]string, error) {
	resolver, err := runtime.DiscoveryResolver(ctx, "iotdb", c.Discovery, c.ServiceName, c.Scheme)
	if err != nil {
		return nil, err
	}
	eps, err := resolver(ctx)
	if err != nil {
		return nil, errutil.Explain(err, "iotdb: resolve service %s", c.ServiceName)
	}
	// Seeds follow the Endpoint eligibility order: healthy non-drained first,
	// then the other healthy ones; only when no endpoint reports healthy do the
	// non-drained and then the remaining non-disabled endpoints fill the list.
	addrs := make([]string, 0, len(eps))
	appendWhere := func(accept func(discovery.Endpoint) bool) int {
		n := 0
		for _, ep := range eps {
			if !ep.Disabled && accept(ep) {
				addrs = append(addrs, ep.Addr)
				n++
			}
		}
		return n
	}
	healthy := appendWhere(func(ep discovery.Endpoint) bool { return ep.Healthy && ep.Weight != 0 })
	healthy += appendWhere(func(ep discovery.Endpoint) bool { return ep.Healthy && ep.Weight == 0 })
	if healthy == 0 {
		appendWhere(func(ep discovery.Endpoint) bool { return ep.Weight != 0 })
		appendWhere(func(ep discovery.Endpoint) bool { return ep.Weight == 0 })
	}
	if len(addrs) == 0 {
		return nil, errutil.Explain(nil, "iotdb: service %s resolved no eligible endpoint", c.ServiceName)
	}
	return addrs, nil
}

// poolConfig projects Config onto the client library's pool configuration. The
// library fixes the SQL dialect when the pool is constructed, so the dialect is
// selected by the pool constructor, not here.
func poolConfig(c Config) (*client.PoolConfig, error) {
	tlsConfig, err := c.TLS.BuildClient()
	if err != nil {
		return nil, errutil.Explain(err, "iotdb: build tls config")
	}
	pc := &client.PoolConfig{
		UserName:        c.Username,
		Password:        c.Password,
		FetchSize:       int32(c.FetchSize),
		TimeZone:        c.TimeZone,
		ConnectRetryMax: c.ConnectRetryMax,
		Database:        c.Database,
	}
	if len(c.NodeURLs) > 0 {
		pc.NodeUrls = c.NodeURLs
	} else {
		pc.Host = c.Host
		pc.Port = strconv.Itoa(c.Port)
	}
	if tlsConfig != nil {
		pc.TLSConfig = &client.TLSConfig{Config: tlsConfig}
	}
	return pc, nil
}

// durationToMillis converts a positive duration to the millisecond value the
// client library takes, keeping at least one millisecond.
func durationToMillis(d time.Duration) int {
	ms := int(d / time.Millisecond)
	if ms < 1 {
		return 1
	}
	return ms
}
