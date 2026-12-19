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

// Package httpserver holds configuration blocks shared by the HTTP server
// starters.
package httpserver

import (
	"time"

	"go-spring.org/cloud/security"
)

// TransportConfig is the listen and transport block shared by the HTTP server
// starters. Embed it anonymously in a starter's Config so these fields bind at
// the same level as the starter's own keys.
//
// Addr is required. TLS carries server semantics: cert-file/key-file is the
// server pair and ca-file requires and verifies client certificates.
type TransportConfig struct {
	Addr         string             `value:"${addr}" expr:"$ != ''"`
	ReadTimeout  time.Duration      `value:"${read-timeout:=5s}"`
	WriteTimeout time.Duration      `value:"${write-timeout:=5s}"`
	IdleTimeout  time.Duration      `value:"${idle-timeout:=60s}"`
	TLS          security.TLSConfig `value:"${tls}"`
}
