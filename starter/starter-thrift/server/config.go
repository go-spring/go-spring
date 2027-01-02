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

package StarterThriftServer

import (
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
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
// carries the server pair: cert-file and key-file.
type Config struct {
	Addr          string             `value:"${addr}" expr:"$ != ''"`
	ClientTimeout time.Duration      `value:"${client-timeout:=0}"`
	Protocol      string             `value:"${protocol:=binary}" expr:"$ in ['binary', 'compact', 'json', 'header']"`
	Transport     string             `value:"${transport:=none}" expr:"$ in ['none', 'buffered', 'framed']"`
	BufferSize    int                `value:"${buffer-size:=4096}"`
	TLS           security.TLSConfig `value:"${tls}"`
}

// Validate is the conf.Validator hook. The header protocol frames its
// messages itself, so it cannot sit on the framed transport: that would frame
// every message a second time and corrupt the wire.
func (c Config) Validate() error {
	if c.Protocol == "header" && c.Transport == "framed" {
		return errutil.Explain(nil, "thrift: protocol header frames by itself and cannot be paired with transport framed; set transport to none")
	}
	return nil
}
