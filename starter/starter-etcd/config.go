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

package StarterEtcd

import (
	"time"

	"go-spring.org/cloud/security"
)

// Settings is the etcd connection block shared by every etcd-backed starter.
// Embed it ANONYMOUSLY in a capability starter's config struct so the keys
// bind flat beside the capability's own (`endpoints`, `username`, ...)
// instead of nesting under an extra name.
//
// Only `endpoints` is required; every other key is optional with a safe default.
type Settings struct {
	// Endpoints lists the etcd cluster nodes to dial. The property key is
	// `endpoints` and takes one address or a comma-separated list (Go-Spring's
	// list binding), so a single node and a cluster share the same key.
	// Required: a missing or empty key fails at binding time — fail-loud, never
	// a silent localhost.
	Endpoints []string `value:"${endpoints}" expr:"len($) > 0"`

	// Username / Password authenticate against etcd when auth is enabled.
	// Leave empty for anonymous clusters.
	Username string `value:"${username:=}"`
	Password string `value:"${password:=}"`

	// DialTimeout bounds the initial connection attempt. The key keeps the
	// SDK's own name — unlike Nacos, whose SDK speaks milliseconds, clientv3
	// takes a duration natively. It is not a probe budget: a startup probe's
	// deadline comes from the caller's ctx (a capability's `ping-timeout`).
	DialTimeout time.Duration `value:"${dial-timeout:=5s}"`

	// TLS configures optional transport-layer security. Off by default. Uses
	// the shared spring/cloud/security block so every starter exposes the same
	// tls.* keys.
	TLS security.TLSConfig `value:"${tls}"`
}
