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

package StarterNacos

import (
	"time"

	"go-spring.org/cloud/security"
)

// Settings is the Nacos server connection block shared by every Nacos-backed
// starter. Embed it ANONYMOUSLY in a capability starter's config struct so the
// keys bind flat beside the capability's own (`server`, `namespace`, ...)
// instead of nesting under an extra name.
//
// Only `server` is required; every other key is optional with a safe default.
type Settings struct {
	// Servers lists the Nacos server addresses, host:port each. The property key
	// is `server` and takes one address or a comma-separated list (Go-Spring's
	// list binding), so a single node and a cluster share the same key.
	// Required: a missing or empty key fails at binding time — fail-loud, never
	// a silent localhost.
	Servers []string `value:"${server}" expr:"len($) > 0"`

	// Namespace is the Nacos namespace id; empty uses "public".
	Namespace string `value:"${namespace:=}"`

	// Username / Password authenticate against Nacos when auth is enabled.
	// Leave empty for anonymous servers.
	Username string `value:"${username:=}"`
	Password string `value:"${password:=}"`

	// Timeout bounds each Nacos API call, including a capability's startup
	// probe when its `ping` switch is on. The SDK speaks milliseconds;
	// [ClientParam] does the conversion, the key stays a duration like every
	// other timeout in the framework.
	Timeout time.Duration `value:"${timeout:=5s}"`

	// Scheme / ContextPath / GRPCPort are server-level options applied to every
	// address in Servers. Empty (or 0) keeps the SDK default — http, /nacos, and
	// server port + 1000 — so leaving them out changes nothing. Set them behind
	// a gateway, reverse proxy, or explicit port map.
	Scheme      string `value:"${scheme:=}"`
	ContextPath string `value:"${context-path:=}"`
	GRPCPort    uint64 `value:"${grpc-port:=0}"`

	// LogDir / CacheDir point the SDK's own files somewhere writable; empty
	// keeps the SDK default (./log and ./cache under the process working
	// directory, which may be read-only in a container). LogLevel is one of
	// debug / info / warn / error; empty means info.
	LogDir   string `value:"${log-dir:=}"`
	CacheDir string `value:"${cache-dir:=}"`
	LogLevel string `value:"${log-level:=}" expr:"$ == '' || $ in ['debug', 'info', 'warn', 'error']"`

	// TLS configures optional transport-layer security for a TLS-enabled Nacos
	// server. Off by default. Uses the shared spring/cloud/security block so
	// every starter exposes the same tls.* keys.
	TLS security.TLSConfig `value:"${tls}"`
}
