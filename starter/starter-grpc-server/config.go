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

package StarterGRPCServer

import (
	"time"

	"go-spring.org/cloud/security"
)

// KeepaliveConfig tunes server-side keepalive enforcement. Zero values leave
// the corresponding gRPC default in place.
type KeepaliveConfig struct {
	Time              time.Duration `value:"${time:=0}"`
	Timeout           time.Duration `value:"${timeout:=0}"`
	MaxConnectionIdle time.Duration `value:"${max-connection-idle:=0}"`
	MaxConnectionAge  time.Duration `value:"${max-connection-age:=0}"`
}

// Config is the gRPC server's listen and transport settings, bound from
// ${spring.grpc.server}. Addr must be explicitly configured; the server does
// not start without it. The size, timeout and keepalive knobs are zero by
// default, which keeps gRPC's own defaults. TLS carries server semantics:
// cert-file/key-file is the server pair and ca-file requires and verifies
// client certificates.
type Config struct {
	Addr                 string             `value:"${addr}" expr:"$ != ''"`
	ConnectionTimeout    time.Duration      `value:"${connection-timeout:=0}"`
	MaxRecvMsgSize       int                `value:"${max-recv-msg-size:=0}"`
	MaxSendMsgSize       int                `value:"${max-send-msg-size:=0}"`
	MaxConcurrentStreams uint32             `value:"${max-concurrent-streams:=0}"`
	Keepalive            KeepaliveConfig    `value:"${keepalive}"`
	TLS                  security.TLSConfig `value:"${tls}"`
}
