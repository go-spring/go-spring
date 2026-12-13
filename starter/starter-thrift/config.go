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
	// RegisterFunc names the [RegisterFunc] bean that binds this instance's
	// processor. Empty means the single RegisterFunc bean in the container — fine
	// while it is the only one, an error once the application contributes several
	// (then name the one to use). Naming a bean that does not exist fails
	// construction. One bean may serve several instances when its function
	// dispatches on the name it is handed.
	RegisterFunc string `value:"${register-func:=}"`

	Addr          string             `value:"${addr}" expr:"$ != ''"`
	ClientTimeout time.Duration      `value:"${client-timeout:=0}"`
	Protocol      string             `value:"${protocol:=binary}"`
	Transport     string             `value:"${transport:=none}"`
	BufferSize    int                `value:"${buffer-size:=4096}"`
	TLS           security.TLSConfig `value:"${tls}"`
}
