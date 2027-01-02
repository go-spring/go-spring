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

// config.go is the config concept: the per-instance Config bound under
// ${spring.elasticsearch}.* and the Driver selection key.

package StarterElasticsearch

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
)

// Config defines Elasticsearch client connection configuration.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance's client, selected by
	// bean name. An entry that does not set it inherits the family-level
	// `spring.elasticsearch.default-driver` (set once for every entry — the form an
	// organization's baseline uses for "all our instances share a driver"); an
	// empty value means the single Driver bean in the container — fine while
	// the bundled [DefaultDriver] is the only one, an error once the
	// application contributes its own. Naming a bean that does not exist fails
	// construction.
	Driver string `value:"${driver:=${spring.elasticsearch.default-driver:=}}"`

	// Addresses is the list of Elasticsearch node addresses to connect to,
	// e.g., "http://127.0.0.1:9200". Multiple addresses can be separated by commas.
	Addresses []string `value:"${addresses:=}"`

	// Username is the username for HTTP Basic Authentication, default is empty.
	Username string `value:"${username:=}"`

	// Password is the password for HTTP Basic Authentication, default is empty.
	Password string `value:"${password:=}"`

	// APIKey is the base64-encoded API key for authorization,
	// takes precedence over Username/Password when set. Default is empty.
	APIKey string `value:"${api-key:=}"`

	// ServiceToken is the service account token for authorization, default is empty.
	ServiceToken string `value:"${service-token:=}"`

	// CloudID is the Elastic Cloud deployment ID.
	// When set, it takes precedence over Addresses. Default is empty.
	CloudID string `value:"${cloud-id:=}"`

	// CertificateFingerprint is the SHA256 hex fingerprint of the CA certificate,
	// used to verify self-signed HTTPS endpoints. Default is empty. It pins the
	// peer certificate in the starter's own connection pool; it conflicts with an
	// enabled tls block (both decide how the server certificate is verified), so
	// set at most one of them.
	CertificateFingerprint string `value:"${certificate-fingerprint:=}"`

	// TLS is the shared security.TLSConfig block (nested keys: tls.enabled,
	// tls.cert-file, tls.key-file, tls.ca-file, tls.server-name,
	// tls.insecure-skip-verify). When enabled it is mapped onto the connection
	// pool's TLSClientConfig (newPool), covering a private CA, a client
	// certificate pair, a peer-name override and skip-verify. The URL scheme
	// ("https://" addresses, CloudID or discovery-scheme=https) still decides
	// whether TLS is negotiated at all. tls.enabled conflicts with
	// certificate-fingerprint.
	TLS security.TLSConfig `value:"${tls}"`

	// CompressRequestBody enables gzip compression of request bodies, default is false.
	CompressRequestBody bool `value:"${compress-request-body:=false}"`

	// EnableMetrics enables the metrics collection of the transport, default is true.
	EnableMetrics bool `value:"${enable-metrics:=true}"`

	// EnableDebugLogger enables the debug logging of the transport, default is false.
	EnableDebugLogger bool `value:"${enable-debug-logger:=false}"`

	// ServiceName routes this entry through service discovery instead of the
	// static Addresses list. The endpoints are resolved at startup to seed the
	// client and fail fast when the service has none; afterwards the client
	// follows the naming service — every retry round picks a live endpoint from
	// the governed loadbalance chain, so an instance joining or leaving (or a
	// whole cluster's addresses being republished) takes effect without a
	// restart. When empty, the static Addresses (or CloudID) are used unchanged.
	// Addressing is the shared discovery-citation block (see discovery.Addressing
	// for the shared contract); the family-specific caveats above the fields it
	// replaced still apply. Discovery is cited by the entry itself — there is no
	// family-wide fallback.
	discovery.Addressing

	// Scheme narrows discovery to endpoints of one transport scheme (e.g. "tls",
	// "https"). Empty (the default) returns every scheme; set it when a service
	// exposes both plain and secure instances and this client should reach only
	// one. Only consulted when ServiceName is set.
	Scheme string `value:"${scheme:=}"`

	// DiscoveryScheme is the URL scheme ("http" or "https") prepended to each
	// discovered "host:port" endpoint, since discovery yields addresses without a
	// scheme. It is only used when ServiceName is set; default is "http".
	DiscoveryScheme string `value:"${discovery-scheme:=http}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// pings the backend once and fails startup if it is unreachable, surfacing
	// misconfiguration early. Default is false: a backend that is not up yet
	// must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The 1500ms default
	// covers what ONE probe pays - dial, TLS handshake, auth and a trivial
	// request - so raise it only for a genuinely slow handshake; a server that
	// is not up yet is a reason to leave Ping off, not a longer wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (readiness/startup probes via starter-actuator). On by
	// default; set false to keep this instance out of the aggregated health
	// report, e.g. for a backend whose downtime must not pull the pod out of
	// rotation.
	Health bool `value:"${health:=true}"`

	// Pool is the shared connection-pool block (see [connpool.Settings]) mapped
	// onto the instance's own net/http transport: max-active is MaxConnsPerHost,
	// the ceiling on connections to one node (0 is no limit), and max-idle is
	// MaxIdleConnsPerHost, the keep-alive depth (0 keeps none). max-lifetime
	// has no counterpart there, since net/http retires a connection by how long
	// it has sat idle, never by its total age, so that knob is not applied.
	Pool connpool.Settings `value:"${pool}"`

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

// Validate enforces the one cross-field rule of this config: the node list must
// come from somewhere. Addresses is optional at bind time because a Cloud
// deployment is named by CloudID and a discovered service by ServiceName —
// requiring the list itself would reject both. A per-field expr cannot express
// "one of three", so the check lives here.
func (c Config) Validate() error {
	if len(c.Addresses) == 0 && c.CloudID == "" && c.ServiceName == "" {
		return errutil.Explain(nil, "elasticsearch: one of addresses, cloud-id or service-name is required")
	}
	if c.CertificateFingerprint != "" {
		if c.TLS.Enabled {
			return errutil.Explain(nil, "elasticsearch: tls.enabled=true conflicts with certificate-fingerprint; configure the CA through the tls block or use the fingerprint alone")
		}
		if fp, err := hex.DecodeString(c.CertificateFingerprint); err != nil || len(fp) != sha256.Size {
			return errutil.Explain(nil, "elasticsearch: certificate-fingerprint must be a SHA256 hex digest")
		}
	}
	return nil
}
