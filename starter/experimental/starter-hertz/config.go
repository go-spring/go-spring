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

package StarterHertz

import (
	"time"

	"go-spring.org/cloud/security"
)

// HealthConfig exposes an optional liveness/readiness endpoint served by the
// starter. It is disabled by default so applications opt in explicitly.
type HealthConfig struct {
	Enabled bool   `value:"${enabled:=false}"`
	Path    string `value:"${path:=/healthz}"`
}

// Config defines Hertz server configuration, bound from ${spring.hertz.server}.
// Unlike gin/echo, Hertz owns its own listener, so the address and the
// read/write/idle timeouts are passed to the engine via server options rather
// than a standard http.Server. MaxBodySize is likewise an engine option
// (WithMaxRequestBodySize), not a middleware. The Middleware block adds the
// built-in cross-cutting middlewares.
type Config struct {
	Addr         string             `value:"${addr}" expr:"$ != ''"`
	ReadTimeout  time.Duration      `value:"${read-timeout:=5s}"`
	WriteTimeout time.Duration      `value:"${write-timeout:=5s}"`
	IdleTimeout  time.Duration      `value:"${idle-timeout:=60s}"`
	MaxBodySize  int                `value:"${max-body-size:=0}"`
	TLS          security.TLSConfig `value:"${tls}"`
	Health       HealthConfig       `value:"${health}"`
	Middleware   MiddlewareConfig   `value:"${middleware}"`
}

// MiddlewareConfig groups the built-in middlewares the starter can install on
// the *server.Hertz before the application's RouterRegister runs. Each block is
// independently toggleable so an application can opt out of any default.
//
// Only Recovery, RequestID and AccessLog are on by default - the three that are
// universally safe and expected of a production server. CORS, Gzip and
// SecureHeaders change request/response behavior or carry security trade-offs,
// so they stay off until an operator opts in. Recovery comes from the hertz
// core; RequestID/CORS/Gzip from hertz-contrib; AccessLog and SecureHeaders are
// self-implemented (the project log package for AccessLog; hertz-contrib/secure
// defaults to an aggressive HSTS + SSL redirect that conflicts with the
// starter's safe-by-default stance).
type MiddlewareConfig struct {
	Recovery      RecoveryConfig      `value:"${recovery}"`
	LoadTest      LoadTestConfig      `value:"${loadtest}"`
	RequestID     RequestIDConfig     `value:"${request-id}"`
	AccessLog     AccessLogConfig     `value:"${access-log}"`
	Tracing       TracingConfig       `value:"${tracing}"`
	Metrics       MetricsConfig       `value:"${metrics}"`
	CORS          CORSConfig          `value:"${cors}"`
	Gzip          GzipConfig          `value:"${gzip}"`
	SecureHeaders SecureHeadersConfig `value:"${secure-headers}"`
}

// LoadTestConfig toggles inbound load-test traffic identification. When enabled
// (the default — one header lookup per request) the LoadTest middleware reads
// the marker header off the incoming request and tags the request context, so
// every downstream handler and outbound client can tell synthetic load apart
// from real traffic through `traffic.IsLoadTest`. Defaults to
// X-Traffic.
type LoadTestConfig struct {
	Enabled bool `value:"${enabled:=true}"`
}

// RecoveryConfig toggles recovery.Recovery. It is on by default: an unrecovered
// panic in a request goroutine would otherwise crash the whole process. The
// starter uses server.New (not server.Default) so this is configurable.
type RecoveryConfig struct {
	Enabled bool `value:"${enabled:=true}"`
}

// RequestIDConfig toggles per-request id generation and propagation. It is on
// by default; the id is read from (or generated for) the X-Request-Id header
// and echoed on the response so callers and logs can correlate a single request
// end to end. The id is also stored on the request context (see
// RequestIDFromContext) so business logs can pick it up.
type RequestIDConfig struct {
	Enabled bool `value:"${enabled:=true}"`
}

// AccessLogConfig toggles structured access logging through the project log
// package (not hlog). It is on by default; the configured health endpoint path
// is auto-skipped so probes do not flood the log. Records are emitted at Warn
// for 4xx and Error for 5xx so failures stand out.
type AccessLogConfig struct {
	Enabled   bool     `value:"${enabled:=true}"`
	SkipPaths []string `value:"${skip-paths:=}"`
}

// CORSConfig enables hertz-contrib/cors. It is off by default: cross-origin
// policy has no safe universal default, so an application must opt in and
// supply origins (or allow all for development). A misconfigured policy fails
// the server at startup with a clear error.
type CORSConfig struct {
	Enabled          bool          `value:"${enabled:=false}"`
	AllowAllOrigins  bool          `value:"${allow-all-origins:=false}"`
	AllowedOrigins   []string      `value:"${allowed-origins:=}"`
	AllowedMethods   []string      `value:"${allowed-methods:=}"`
	AllowedHeaders   []string      `value:"${allowed-headers:=}"`
	ExposeHeaders    []string      `value:"${expose-headers:=}"`
	AllowCredentials bool          `value:"${allow-credentials:=false}"`
	MaxAge           time.Duration `value:"${max-age:=0s}"`
}

// GzipConfig enables hertz-contrib/gzip response compression. It is off by
// default. Level follows compress/gzip semantics (1=BestSpeed ..
// 9=BestCompression, -1=DefaultCompression).
type GzipConfig struct {
	Enabled bool `value:"${enabled:=false}"`
	Level   int  `value:"${level:=5}"`
}

// SecureHeadersConfig toggles a small set of safe response headers
// (X-Content-Type-Options, X-Frame-Options, Referrer-Policy). It is off by
// default. HSTS is emitted only when TLS is enabled and explicitly opted in,
// since sending Strict-Transport-Security over plain HTTP is a no-op that can
// mislead operators into thinking transport is pinned.
type SecureHeadersConfig struct {
	Enabled bool       `value:"${enabled:=false}"`
	HSTS    HSTSConfig `value:"${hsts}"`
}

// HSTSConfig controls the Strict-Transport-Security header, emitted only on
// HTTPS connections.
type HSTSConfig struct {
	Enabled           bool          `value:"${enabled:=false}"`
	MaxAge            time.Duration `value:"${max-age:=0s}"`
	IncludeSubDomains bool          `value:"${include-sub-domains:=false}"`
	Preload           bool          `value:"${preload:=false}"`
}

// TracingConfig toggles the per-request tracing middleware that starts and ends
// an OTel server span on every request. It is on by default: the middleware is a
// no-op when starter-otel is not imported, so enabling it upfront means one less
// config to flip when adopting OTel.
type TracingConfig struct {
	Enabled bool `value:"${enabled:=true}"`
}

// MetricsConfig toggles the per-request HTTP metrics middleware that records
// request count, duration, and in-flight gauge through the global MeterProvider.
// It is on by default: the middleware is a no-op when starter-otel is not
// imported, so enabling it upfront means one less config to flip when adopting
// OTel.
type MetricsConfig struct {
	Enabled bool `value:"${enabled:=true}"`
}
