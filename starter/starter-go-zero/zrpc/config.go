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

package StarterGoZeroZRPC

import (
	"net"
	"strconv"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// Config is the go-zero zrpc server's endpoint and configuration, bound from
// ${spring.go-zero-zrpc}. There is one zrpc server per process, so the key has
// no instance name.
//
// Addr is the one key the starter requires: the server does not exist without
// an endpoint. Everything the native zrpc.RpcServerConf carries — the service
// name, etcd registration, timeouts, health, auth, middlewares and the
// tracing/metrics agents — comes from the native config file, not from
// parallel Go-Spring keys. TLS is the exception: the native RpcServerConf has
// no TLS field (go-zero passes it as a grpc.ServerOption in code), so the
// shared tls block is the key for it.
type Config struct {
	// Addr is the listen address passed to RpcServerConf.ListenOn.
	Addr string `value:"${addr}" expr:"$ != ''"`

	// Name overrides the native RpcServerConf.Name. Empty leaves the file's
	// name in place; when neither is set the starter uses "go-zero".
	Name string `value:"${name:=}"`

	// ConfigFile names a native go-zero configuration file (.yaml, .yml,
	// .json, .json5 or .toml). It is loaded with go-zero's own conf.Load, so
	// the file gets go-zero's documented defaults and the same key names the
	// framework documents. Addr still owns the endpoint: the file's ListenOn
	// is replaced by Addr.
	//
	// The file is the one path for RpcServerConf. There is no second,
	// code-level mirror of its fields; other grpc.ServerOptions are native
	// code the [Server] bean hands to [NewInstance].
	ConfigFile string `value:"${config-file:=}"`

	// TLS turns the gRPC listener into a TLS one. cert-file and key-file are
	// the server pair (both required); ca-file is the bundle of CAs trusted to
	// sign client certificates, so setting it requires and verifies client
	// certificates. server-name and insecure-skip-verify are client-side knobs
	// and have no effect here. Off by default: the server is plaintext, and
	// the Server bean keeps the native way (a grpc.Creds option) open.
	TLS security.TLSConfig `value:"${tls}"`
}

// tlsServerOption builds the grpc.ServerOption that carries the tls block's
// server *tls.Config, or nil when the block is off. It is added before the
// options the [Server] bean hands [NewInstance], so those can still replace
// the credentials.
func (c Config) tlsServerOption() (grpc.ServerOption, error) {
	tlsCfg, err := c.TLS.BuildServer()
	if err != nil {
		return nil, errutil.Explain(err, "go-zero zrpc: build tls")
	}
	if tlsCfg == nil {
		return nil, nil
	}
	return grpc.Creds(credentials.NewTLS(tlsCfg)), nil
}

// Validate checks Addr at bind time through checkAddr, so a malformed address
// fails before the Server bean is constructed.
func (c Config) Validate() error {
	return c.checkAddr()
}

// checkAddr validates Addr as host:port with a port in 1..65535. ListenOn takes
// the whole string, so an empty host (all interfaces) is left as is.
func (c Config) checkAddr() error {
	_, port, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return errutil.Explain(err, "go-zero zrpc: parse addr %q", c.Addr)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n > 65535 {
		return errutil.Explain(err, "go-zero zrpc: invalid port %q in addr %q", port, c.Addr)
	}
	return nil
}

// RpcServerConf builds the native zrpc.RpcServerConf from the config file (or
// go-zero's defaults when no file is configured) and this entry's endpoint.
//
// Loading through conf.Load is deliberate: it is the same loader go-zero's own
// main uses, so json tags, embedded ServiceConf fields and `json:"default=..."`
// values all behave exactly as documented. A file that does not parse stops
// construction with its path in the error.
func (c Config) RpcServerConf() (zrpc.RpcServerConf, error) {
	var rc zrpc.RpcServerConf
	if c.ConfigFile != "" {
		if err := conf.Load(c.ConfigFile, &rc); err != nil {
			return zrpc.RpcServerConf{}, errutil.Explain(err, "go-zero zrpc: load config %s", c.ConfigFile)
		}
	} else if err := conf.FillDefault(&rc); err != nil {
		return zrpc.RpcServerConf{}, errutil.Explain(err, "go-zero zrpc: apply defaults")
	}

	if err := c.checkAddr(); err != nil {
		return zrpc.RpcServerConf{}, err
	}
	rc.ListenOn = c.Addr
	if c.Name != "" {
		rc.Name = c.Name
	}
	if rc.Name == "" {
		rc.Name = "go-zero"
	}
	return rc, nil
}
