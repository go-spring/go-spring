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

package StarterMilvus

import (
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
)

// Config defines one Milvus connection.
type Config struct {
	// Addr is the Milvus gRPC endpoint, "host:19530". Required.
	Addr string `value:"${addr}" expr:"$ != ''"`

	// Database is the default database for this client (default "default").
	Database string `value:"${database:=default}"`

	// Username / Password authenticate when the Milvus cluster has auth on.
	Username string `value:"${username:=}"`
	Password string `value:"${password:=}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// probes the backend once with HealthCheck (ListCollections) and fails
	// startup if it is unreachable, surfacing misconfiguration early. Default
	// is false: construction does not dial (the SDK client is built lazily),
	// so a backend that is not up yet does not block startup; connectivity
	// problems surface on first use.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping: one auth-verifying
	// ListCollections round trip, including lazy connection establishment.
	// The 1500ms default covers what that probe pays; raise it only for a
	// genuinely slow handshake.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (readiness/startup probes via starter-actuator). On by
	// default; set false to keep this instance out of the aggregated health
	// report, e.g. for a backend whose downtime must not pull the pod out of
	// rotation.
	Health bool `value:"${health:=true}"`

	// TLS configures the certificate surface of the gRPC connection to the
	// Milvus endpoint: a CA bundle (tls.ca-file) for a privately signed server,
	// a client pair (tls.cert-file / tls.key-file) when the cluster requires
	// client certificates, the expected peer name (tls.server-name) and an
	// insecure escape hatch. Off by default. When enabled, keep addr as
	// host:port with no scheme: the block is what turns TLS on, and its
	// credentials replace whatever the SDK derives from an https:// address.
	TLS security.TLSConfig `value:"${tls}"`

	// The embedded [resilience.TimeoutRetry] is this instance's STATIC
	// timeout/retry baseline, seeded into the governance channel at
	// construction: the policy a call runs under when the pushed document
	// names no rule for this label — a pushed rule always wins, so this is
	// the "set a sensible default in config, adjust urgently through
	// governance" split. A leg left unset adopts the family's conservative
	// floor for it, field-wise (see [resilience.Conservative]) — no budget
	// leg ever stays open. Keys: timeout, connect-timeout, retry.* — the
	// same shape [discovery.Addressing] uses for its shared block.
	resilience.TimeoutRetry
}
