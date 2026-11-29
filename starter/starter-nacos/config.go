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
	"go-spring.org/cloud/security"
)

// Settings is the Nacos server connection block shared by every Nacos-backed
// starter. Embed it ANONYMOUSLY in a capability starter's config struct:
// anonymous embedding binds these fields at the enclosing block's level, so
// the property keys stay what they have always been (`server`, `namespace`,
// ...) rather than nesting under an extra name.
type Settings struct {
	// Server is the Nacos server address, host:port, e.g. "127.0.0.1:8848".
	// Required: setting it is what activates the starter (fail-loud opt-in, no
	// silent localhost).
	Server string `value:"${server}" expr:"$ != ''"`

	// Namespace is the Nacos namespace id; empty uses "public".
	Namespace string `value:"${namespace:=}"`

	// Username / Password authenticate against Nacos when auth is enabled.
	// Leave empty for anonymous servers.
	Username string `value:"${username:=}"`
	Password string `value:"${password:=}"`

	// TimeoutMs bounds each Nacos API call (the SDK speaks milliseconds),
	// including a capability's startup probe when its `ping` switch is on. A
	// capability that exposes its own timeout key copies it in here.
	TimeoutMs uint64 `value:"${timeout-ms:=5000}"`

	// TLS configures optional transport-layer security for a TLS-enabled Nacos
	// server. Off by default. Uses the shared spring/cloud/security block so
	// every starter exposes the same tls.* keys.
	TLS security.TLSConfig `value:"${tls}"`
}
