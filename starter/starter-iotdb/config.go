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

package StarterIoTDB

import (
	"net"
	"strconv"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
)

// Model names the IoTDB data model an instance speaks.
const (
	ModelTable = "table"
	ModelTree  = "tree"
)

// Config defines one IoTDB client instance.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance's client,
	// selected by bean name. An entry that does not set it inherits the
	// family-level `spring.iotdb.default-driver` (set once for every entry — the
	// form an organization's baseline uses for "all our instances share a
	// driver"); an empty value means the single Driver bean in the container —
	// fine while the bundled [DefaultDriver] is the only one, an error once the
	// application contributes its own. Naming a bean that does not exist fails
	// construction.
	Driver string `value:"${driver:=${spring.iotdb.default-driver:=}}"`

	// Model selects the IoTDB data model: "table" (the default) or "tree". The
	// table model uses the relational table SQL dialect and the table session
	// pool; the tree model uses the tree SQL dialect and the tree session pool.
	Model string `value:"${model:=table}" expr:"$ == 'table' || $ == 'tree'"`

	// Host is the RPC host of a standalone server. Set Host and Port, or
	// NodeURLs; the two address forms are mutually exclusive.
	Host string `value:"${host:=}"`

	// Port is the RPC port of a standalone server. Ignored when NodeURLs is set.
	Port int `value:"${port:=6667}" expr:"$ >= 0 && $ < 65536"`

	// NodeURLs lists RPC endpoints ("host:port") for a cluster or double-live
	// deployment. The client tries them in order; IPv6 endpoints use the
	// bracketed form. Each port must be a number from 1 to 65535. Set NodeURLs
	// instead of Host: the two forms are mutually exclusive.
	NodeURLs []string `value:"${node-urls:=}"`

	// Addressing routes the entry through service discovery instead of the fixed
	// address forms above. ServiceName names the service to resolve and Discovery
	// cites the backend bean; the driver resolves the endpoint snapshot at
	// construction and seeds the native pool with those RPC endpoints. Mesh mode
	// ignores ServiceName: the sidecar owns discovery and the fixed address is
	// dialed. See discovery.Addressing for the shared contract.
	discovery.Addressing

	// Scheme narrows discovery to endpoints of one transport scheme (e.g. "tls").
	// Empty (the default) returns every scheme; set it when a service exposes
	// both plain and secure instances and this client should reach only one.
	// Only consulted when ServiceName is set.
	Scheme string `value:"${scheme:=}"`

	// Username is the IoTDB user. Username and Password must be set together;
	// both empty means anonymous access.
	Username string `value:"${username:=}"`

	// Password is the IoTDB password.
	Password string `value:"${password:=}"`

	// Database is the session's initial database. For the table model it selects
	// the database; leave it empty for the tree model unless the server requires
	// one.
	Database string `value:"${database:=}"`

	// FetchSize is the number of rows fetched per round trip.
	FetchSize int `value:"${fetch-size:=1024}" expr:"$ > 0"`

	// TimeZone is the session time zone. Set UTC for time-zone-neutral
	// deployments.
	TimeZone string `value:"${time-zone:=Asia/Shanghai}"`

	// ConnectRetryMax is how many times the client retries a connection while
	// reconnecting.
	ConnectRetryMax int `value:"${connect-retry-max:=3}" expr:"$ > 0"`

	// Pool configures the native session pool shared by both models.
	Pool PoolSettings `value:"${pool}"`

	// TLS enables and configures client-side TLS. Off by default.
	TLS security.TLSConfig `value:"${tls}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// probes the backend once and fails startup when it is unreachable. The
	// probe is off by default so a backend that is not up yet does not block
	// startup; connectivity problems surface on first use.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The default covers one
	// connect, authentication and a trivial probe.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this instance (readiness/startup probes via starter-actuator). On by
	// default; set false to keep this instance out of the aggregated health
	// report.
	Health bool `value:"${health:=true}"`

	// RetryWrites lifts the no-retry guard on Insert and Exec. Off by default:
	// a governance retry re-runs the call as a new request, so a write whose
	// reply was lost may execute twice. Turn it on only for writes made
	// idempotent by the caller, and own that guarantee.
	RetryWrites bool `value:"${retry-writes:=false}"`

	// The embedded [resilience.TimeoutRetry] is this instance's static
	// timeout/retry baseline, seeded into the governance channel at
	// construction. A pushed rule wins. An unset timeout or connect-timeout leg
	// adopts the family's conservative floor; a zero retry schedule means no
	// retry. Keys: timeout, connect-timeout, retry.*.
	resilience.TimeoutRetry
}

// PoolSettings configures the native session pool of one IoTDB client: the
// shared [connpool.Settings] block plus the few native knobs it has no
// counterpart for. MaxActive maps to the pool's session ceiling; MaxIdle and
// MaxLifetime are accepted for a shared pool baseline and ignored by the
// native pool.
type PoolSettings struct {
	connpool.Settings

	// ConnectionTimeout is the transport connection timeout the client library
	// applies when it opens a standalone session. The cluster (node-urls) session
	// path does not receive this budget.
	ConnectionTimeout time.Duration `value:"${connection-timeout:=5s}" expr:"int($) > 0"`

	// WaitTimeout bounds waiting for a free session when the pool is exhausted.
	WaitTimeout time.Duration `value:"${wait-timeout:=5s}" expr:"int($) > 0"`

	// Compression enables RPC compression on this pool's sessions.
	Compression bool `value:"${compression:=false}"`
}

// Validate enforces the cross-field rules the tag expressions cannot express,
// and mirrors the single-field bounds in the expr tags so a hand-built Config
// (which skips the binder) gets the same checks. It is called when the
// configuration is bound and again by the default driver for a hand-built
// Config.
func (c Config) Validate() error {
	switch c.Model {
	case ModelTable, ModelTree:
	default:
		return errutil.Explain(nil, "iotdb: model must be %q or %q, got %q", ModelTable, ModelTree, c.Model)
	}
	if c.Host == "" && len(c.NodeURLs) == 0 && c.ServiceName == "" {
		return errutil.Explain(nil, "iotdb: address is required: set host/port, node-urls or service-name")
	}
	if c.Host != "" && len(c.NodeURLs) > 0 {
		return errutil.Explain(nil, "iotdb: host/port and node-urls are mutually exclusive")
	}
	if c.Host != "" {
		if _, _, err := net.SplitHostPort(c.Host); err == nil {
			return errutil.Explain(nil, "iotdb: host %q must not include a port; set port separately", c.Host)
		}
		if c.Port <= 0 || c.Port > 65535 {
			return errutil.Explain(nil, "iotdb: port must be between 1 and 65535, got %d", c.Port)
		}
	}
	for _, raw := range c.NodeURLs {
		host, port, err := net.SplitHostPort(raw)
		if err != nil {
			return errutil.Explain(err, "iotdb: invalid node-urls entry %q", raw)
		}
		if host == "" || port == "" {
			return errutil.Explain(nil, "iotdb: invalid node-urls entry %q: host and port must be non-empty", raw)
		}
		portNumber, err := strconv.Atoi(port)
		if err != nil {
			return errutil.Explain(nil, "iotdb: invalid node-urls entry %q: port must be a number", raw)
		}
		if portNumber < 1 || portNumber > 65535 {
			return errutil.Explain(nil, "iotdb: invalid node-urls entry %q: port must be between 1 and 65535", raw)
		}
	}
	if (c.Username == "") != (c.Password == "") {
		return errutil.Explain(nil, "iotdb: username and password must be set together")
	}
	if c.FetchSize <= 0 {
		return errutil.Explain(nil, "iotdb: fetch-size must be positive, got %d", c.FetchSize)
	}
	if c.FetchSize > 1<<31-1 {
		return errutil.Explain(nil, "iotdb: fetch-size %d is too large", c.FetchSize)
	}
	if c.ConnectRetryMax <= 0 {
		return errutil.Explain(nil, "iotdb: connect-retry-max must be positive, got %d", c.ConnectRetryMax)
	}
	if c.PingTimeout <= 0 {
		return errutil.Explain(nil, "iotdb: ping-timeout must be positive")
	}
	if c.Pool.MaxActive <= 0 {
		return errutil.Explain(nil, "iotdb: pool.max-active must be positive, got %d", c.Pool.MaxActive)
	}
	if c.Pool.ConnectionTimeout <= 0 {
		return errutil.Explain(nil, "iotdb: pool.connection-timeout must be positive")
	}
	if c.Pool.WaitTimeout <= 0 {
		return errutil.Explain(nil, "iotdb: pool.wait-timeout must be positive")
	}
	return nil
}

// serviceAddress names an instance for logs and governance: the first node URL
// for a cluster, or host:port for a standalone server.
func serviceAddress(c Config) string {
	if len(c.NodeURLs) > 0 {
		return c.NodeURLs[0]
	}
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}
