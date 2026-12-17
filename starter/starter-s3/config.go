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

package StarterS3

import (
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
)

// Config defines the S3-protocol object storage client configuration.
//
// The starter speaks the S3 protocol through minio-go, so one config surface
// covers MinIO and AWS S3 natively, and the S3-compatible endpoints of other
// clouds (Aliyun OSS, Tencent COS, etc.); see README for the compatibility
// notes. Fields are intentionally flat, mirroring minio.Options.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance's client,
	// selected by bean name. An entry that does not set it inherits the family-level
	// `spring.s3.default-driver` (set once for every entry — the form an
	// organization's baseline uses for "all our instances share a driver"); an
	// empty value means the single Driver bean in the container — fine while
	// the bundled [DefaultDriver] is the only one, an error once the
	// application contributes its own. Naming a bean that does not exist fails
	// construction.
	Driver string `value:"${driver:=${spring.s3.default-driver:=}}"`

	// Endpoint is the S3 endpoint, host:port without scheme,
	// e.g., "127.0.0.1:9000" or "s3.amazonaws.com".
	Endpoint string `value:"${endpoint}" expr:"$ != ''"`

	// AccessKeyID is the access key of the static credential pair.
	AccessKeyID string `value:"${access-key-id}" expr:"$ != ''"`

	// SecretAccessKey is the secret key of the static credential pair.
	SecretAccessKey string `value:"${secret-access-key}" expr:"$ != ''"`

	// SessionToken is the optional session token (temporary credentials).
	SessionToken string `value:"${session-token:=}"`

	// Region is the bucket region, e.g., "us-east-1".
	Region string `value:"${region:=us-east-1}"`

	// UseSSL enables HTTPS towards the endpoint.
	UseSSL bool `value:"${use-ssl:=false}"`

	// BucketLookup selects how bucket names are addressed in URLs: "auto"
	// (the client decides), "virtual-host" (bucket.endpoint), "path"
	// (endpoint/bucket) or "dns". Some S3-compatible clouds only support the
	// path style.
	BucketLookup string `value:"${bucket-lookup:=auto}" expr:"$ in ['auto', 'virtual-host', 'path', 'dns']"`

	// Ping enables the startup connectivity probe: when true the constructor
	// pings the backend once and fails startup if it is unreachable, surfacing
	// misconfiguration early. Default is false: a backend that is not up yet
	// must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

	// Pool is the shared connection-pool block (see [connpool.Settings]) every
	// pooled starter binds the same way, mapped onto the client's HTTP
	// transport: MaxActive is the per-host ceiling on connections in flight
	// (requests beyond it queue for the next release), MaxIdle the idle
	// keep-alive depth per host — 0 parks nothing, so every request dials
	// afresh. MaxLifetime has no counterpart here: net/http retires a
	// connection by how long it has sat IDLE, not by total age, so the knob is
	// dropped (see [NewTransport]). The pool's live counters are registered
	// with the runtime's pool observer, when it carries one.
	Pool connpool.Settings `value:"${pool}"`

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
