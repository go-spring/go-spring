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

package StarterThrift

import (
	"time"

	"go-spring.org/cloud/security"
)

// Config is one Thrift server instance's listen and wire settings, bound
// from ${spring.thrift.<name>}. Addr must be explicitly configured; the
// instance does not exist without it.
//
// Protocol selects the on-the-wire message encoding and must match the
// client (binary/compact/json/header). Transport selects an optional transport
// wrapper: "none" keeps the raw socket, while "buffered" and "framed" wrap it
// — "framed" is required by many cross-language clients. Both settings must be
// paired with a matching client; a mismatch corrupts the wire protocol. TLS
// carries server semantics: cert-file/key-file is the server pair and ca-file
// requires and verifies client certificates.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance, selected by
	// bean name. An entry that does not set it inherits the family-level key
	// `spring.thrift.default-driver` (set once for every entry); an empty value
	// means the single Driver bean in the container — fine while the bundled
	// [DefaultDriver] is the only one, an error once the application contributes
	// its own. Naming a bean that does not exist fails construction.
	Driver string `value:"${driver:=${spring.thrift.default-driver:=}}"`

	Addr          string             `value:"${addr}" expr:"$ != ''"`
	ClientTimeout time.Duration      `value:"${client-timeout:=0}"`
	Protocol      string             `value:"${protocol:=binary}"`
	Transport     string             `value:"${transport:=none}"`
	BufferSize    int                `value:"${buffer-size:=4096}"`
	TLS           security.TLSConfig `value:"${tls}"`
}
