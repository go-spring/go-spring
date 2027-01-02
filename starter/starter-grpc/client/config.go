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

package StarterGRPCClient

import (
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
)

// Config binds one gRPC client entry under "${spring.grpc-client.<name>}". Each
// entry contributes one [Client] bean named after the entry. An entry is
// addressed either by a fixed address or by a discovery service name, never
// both taking effect at once (service-name wins, see [discovery.Addressing]).
type Config struct {
	// Driver names the [Driver] bean that assembles this entry's connection,
	// selected by bean name. An entry that does not set it inherits the
	// family-level `spring.grpc-client.default-driver`; an empty value means the
	// single Driver bean in the container — fine while the bundled
	// [DefaultDriver] is the only one, an error once the application contributes
	// its own. Naming a bean that does not exist fails construction.
	Driver string `value:"${driver:=${spring.grpc-client.default-driver:=}}"`

	// Addr is the direct "host:port" target to dial. Used when ServiceName is
	// empty (or mesh mode ignores ServiceName). An entry that also sets
	// ServiceName routes through discovery and Addr is ignored — the starter
	// warns so the leftover is visible.
	Addr string `value:"${addr:=}"`

	// Addressing carries the shared service-name / discovery keys: ServiceName
	// routes through discovery and load balancing, and Discovery names the
	// backend that resolves it (resolved against the runtime's discovery
	// directory). There is no family-wide fallback; an entry that routes by
	// service-name names its backend here.
	discovery.Addressing

	// TLS configures the transport credentials: when enabled the connection
	// uses TLS with the configured CA, client key pair and peer name; when
	// disabled it uses gRPC's plaintext insecure credentials.
	TLS security.TLSConfig `value:"${tls}"`

	// The embedded [resilience.TimeoutRetry] is this entry's STATIC
	// timeout/retry baseline, seeded into the governance channel at
	// construction: the policy a call runs under when the pushed document names
	// no rule for this label.
	resilience.TimeoutRetry
}

// Validate enforces at least one of addr or service-name, the cross-field rule
// a per-field expr cannot express. It is the conf.Validator binding hook, so a
// bad entry stops startup before any bean is built.
func (c Config) Validate() error {
	return errutil.RequireAny("grpc-client",
		errutil.Field{Name: "addr", Value: c.Addr},
		errutil.Field{Name: "service-name", Value: c.ServiceName},
	)
}
