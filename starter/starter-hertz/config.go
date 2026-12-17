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

// Config is one Hertz server instance's listen and transport settings, bound
// from ${spring.hertz.<name>}. Addr must be explicitly configured; the instance
// does not exist without it. TLS carries server semantics: cert-file/key-file is
// the server pair and ca-file requires and verifies client certificates.
type Config struct {
	Addr         string             `value:"${addr}" expr:"$ != ''"`
	ReadTimeout  time.Duration      `value:"${read-timeout:=5s}"`
	WriteTimeout time.Duration      `value:"${write-timeout:=5s}"`
	IdleTimeout  time.Duration      `value:"${idle-timeout:=60s}"`
	TLS          security.TLSConfig `value:"${tls}"`

	// Driver names the [Driver] bean that assembles this instance, selected by
	// bean name. An entry that does not set it inherits the family-level key
	// `spring.hertz.default-driver` (set once for every entry — the form an
	// organization's baseline uses for "all our hertz servers share a driver");
	// an empty value means the single Driver bean in the container — fine while
	// the bundled [DefaultDriver] is the only one, an error once the application
	// contributes its own. Naming a bean that does not exist fails construction.
	Driver string `value:"${driver:=${spring.hertz.default-driver:=}}"`
}
