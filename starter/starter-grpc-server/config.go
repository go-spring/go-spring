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
	"go-spring.org/stdlib/errutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"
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

// Config is one gRPC server instance's listen and transport settings, bound
// from ${spring.grpc.<name>}. Addr must be explicitly configured; the instance
// does not exist without it. The size, timeout and keepalive knobs are zero by
// default, which keeps gRPC's own defaults. TLS carries server semantics:
// cert-file/key-file is the server pair and ca-file requires and verifies
// client certificates.
type Config struct {
	// RegisterFunc names the [RegisterFunc] bean that registers this instance's
	// services. Empty means the single RegisterFunc bean in the container — fine
	// while it is the only one, an error once the application contributes several
	// (then name the one to use). Naming a bean that does not exist fails
	// construction. One bean may serve several instances when its function
	// dispatches on the name it is handed.
	RegisterFunc string `value:"${register-func:=}"`

	Addr                 string             `value:"${addr}" expr:"$ != ''"`
	ConnectionTimeout    time.Duration      `value:"${connection-timeout:=0}"`
	MaxRecvMsgSize       int                `value:"${max-recv-msg-size:=0}"`
	MaxSendMsgSize       int                `value:"${max-send-msg-size:=0}"`
	MaxConcurrentStreams uint32             `value:"${max-concurrent-streams:=0}"`
	Keepalive            KeepaliveConfig    `value:"${keepalive}"`
	TLS                  security.TLSConfig `value:"${tls}"`
}

// ServerOptions maps the bound Config onto grpc.ServerOption values: the
// size, timeout and keepalive knobs that are set, then TLS. NewServer applies
// them before the application's OptionsFunc and before any service is
// registered.
func (c Config) ServerOptions() ([]grpc.ServerOption, error) {
	var opts []grpc.ServerOption
	if c.ConnectionTimeout > 0 {
		opts = append(opts, grpc.ConnectionTimeout(c.ConnectionTimeout))
	}
	if c.MaxRecvMsgSize > 0 {
		opts = append(opts, grpc.MaxRecvMsgSize(c.MaxRecvMsgSize))
	}
	if c.MaxSendMsgSize > 0 {
		opts = append(opts, grpc.MaxSendMsgSize(c.MaxSendMsgSize))
	}
	if c.MaxConcurrentStreams > 0 {
		opts = append(opts, grpc.MaxConcurrentStreams(c.MaxConcurrentStreams))
	}
	ka := c.Keepalive
	if ka.Time > 0 || ka.Timeout > 0 || ka.MaxConnectionIdle > 0 || ka.MaxConnectionAge > 0 {
		opts = append(opts, grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:              ka.Time,
			Timeout:           ka.Timeout,
			MaxConnectionIdle: ka.MaxConnectionIdle,
			MaxConnectionAge:  ka.MaxConnectionAge,
		}))
	}
	if c.TLS.Enabled {
		tlsCfg, err := c.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "grpc: build TLS")
		}
		opts = append(opts, grpc.Creds(credentials.NewTLS(tlsCfg)))
	}
	return opts, nil
}
