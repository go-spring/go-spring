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
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/zrpc"
)

// Config is the go-zero zrpc.RpcServer's listen and identity settings, bound
// from ${spring.go-zero-zrpc}. There is one server per process, so the key has
// no instance name. Addr must be explicitly configured; the server does not
// exist without it. Everything else the native RpcServerConf can tune (the etcd
// registry, timeouts, auth, middlewares and the go-zero tracing/metrics
// agents) is set by the application's [OptionsFunc].
type Config struct {
	Addr string `value:"${addr}" expr:"$ != ''"`
	Name string `value:"${name:=go-zero}"`
}

// RpcServerConf maps the bound Config onto the zrpc.RpcServerConf the server
// is built from. [NewServer] calls it before the application's [OptionsFunc],
// which sets the registry (Etcd), timeouts, auth, middlewares and the
// tracing/metrics agents on the returned value.
//
// Only ServiceConf.Name and ListenOn are filled. Every other field keeps its
// Go zero value — not the `json:"default=..."` default go-zero applies when it
// loads a config file. In particular Health, the middlewares and Timeout are
// off unless an OptionsFunc sets them, which is deliberate: the starter adds no
// policy of its own.
func (c Config) RpcServerConf() zrpc.RpcServerConf {
	return zrpc.RpcServerConf{
		ServiceConf: service.ServiceConf{Name: c.Name},
		ListenOn:    c.Addr,
	}
}
