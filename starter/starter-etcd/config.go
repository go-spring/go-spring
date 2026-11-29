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
// Embed it ANONYMOUSLY in a capability starter's config struct: anonymous
// embedding binds these fields at the enclosing block's level, so the property
// keys stay exactly what they have always been (`endpoints`, `username`, ...)
// rather than nesting under an extra name.
type Settings struct {
	// Endpoints lists the etcd cluster nodes to dial. Required: an empty list
	// is rejected at binding time so a misconfigured block never boots silently.
	Endpoints []string `value:"${endpoints}" expr:"len($) > 0"`

	// Username / Password authenticate against etcd when auth is enabled.
	// Leave empty for anonymous clusters.
	Username string `value:"${username:=}"`
	Password string `value:"${password:=}"`

	// DialTimeout bounds the initial connection attempt. A capability that
	// enables its startup probe also uses it as the probe's budget.
	DialTimeout time.Duration `value:"${dial-timeout:=5s}"`

	// TLS configures optional transport-layer security. Off by default. Uses
	// the shared spring/cloud/security block so every starter exposes the same
	// tls.* keys.
	TLS security.TLSConfig `value:"${tls}"`
}
