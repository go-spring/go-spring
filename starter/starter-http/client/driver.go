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

package StarterHTTPClient

import (
	"context"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/stdlib/errutil"
)

// Driver defines how to create one configured entry's [Transport] — THE
// extension point for customizing HTTP client assembly. It is a CONTAINER
// BEAN: the starter registers the bundled [DefaultDriver] unconditionally, and
// a company may provide its own Driver bean (its constructor returns
// StarterHTTPClient.Driver) — the entry's ${driver} key decides which one
// assembles it. Because a custom driver is a bean, it may inject the
// configuration it needs at wiring time. Per-entry differences still reach the
// driver via the `name` and `config Config` it is called with. The name is
// OPAQUE to the driver: use it for logs, errors and labels, and pass it down to
// what it builds — but never branch on it. Per-instance differences belong in
// Config; picking another implementation belongs to the entry's ${driver} key.
//
// The driver owns the FULL assembly and returns the entry's [Transport], fully
// assembled: the RoundTripper plus Close, which releases its discovery watch
// and resilience executor. The bundled DefaultDriver simply delegates to
// [NewTransport] — the one-shot standard assembly (trace + TLS + discovery/LB +
// governance resilience + fault/observe + traffic). Two customization shapes:
//
//   - ADD to the default: embed DefaultDriver (which delegates to
//     [NewTransport]), then wrap the returned Transport's RoundTripper with
//     your extras — auth headers, custom metrics, request filters.
//   - REPLACE: build the transport entirely your own way — e.g. call
//     [NewTransport] with a custom Base (proxy, pool tuning) or wrap the whole
//     chain; you own what the standard assembly would have done, including the
//     teardown carried by Transport.Close.
//
// The entry's ${discovery} label rides on the config: when config.Discovery is
// set the driver resolves it against runtime.Directory, failing construction
// when the label names no bean. It is read here rather than carried on the
// runtime so a custom driver sees the same label the entry declared and can
// resolve (or replace) that backend itself.
//
// runtime is the runtime the container injected into the starter —
// the family's sole injection point, required (wiring fails fast when no
// runtime bean exists).
// It is handed to the driver rather than read from a package-level seam, so
// a custom driver can wrap, replace or simply forward it; the bundled
// DefaultDriver forwards it to [NewTransport] verbatim. The load-test
// convention rides on it as [outbound.Runtime.Traffic].
type Driver interface {
	CreateTransport(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*Transport, error)
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard [NewTransport] assembly driven by the bound Config.
type DefaultDriver struct{}

// CreateTransport resolves the entry's ${discovery} label against
// runtime.Directory, then maps the bound Config onto [NewTransport]'s input and
// assembles the transport. Everything — trace, TLS surface, the
// governance-resolved resilience executor, the fault and observe wrap — is
// [NewTransport]'s. runtime is forwarded verbatim.
func (DefaultDriver) CreateTransport(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*Transport, error) {
	var backend discovery.Discovery
	if config.Discovery != "" {
		b, ok := runtime.Directory.Get(config.Discovery)
		if !ok {
			return nil, errutil.Explain(nil, "http-client: entry %q cites discovery backend %q but no such backend exists (registered: %v)", name, config.Discovery, runtime.Directory.Names())
		}
		backend = b
	}
	return NewTransport(ctx, config.toTransportConfig(backend), runtime)
}
