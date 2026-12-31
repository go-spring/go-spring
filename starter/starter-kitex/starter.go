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

// Package StarterKitex runs one Kitex server as a Go-Spring starter bean,
// following Kitex's own model: one server per process, configured by native
// server options rather than by a framework config file. The server is
// registered as one [ServerStarter] bean, named "kitex" and exported as a
// gs.Server.
//
// # Configuration
//
// The starter binds the listener, the service name and one native switch:
//
//	spring.kitex.addr=127.0.0.1:8888
//	spring.kitex.name=echo-service
//	spring.kitex.compatible-unary-middleware=true
//	spring.kitex.tls.enabled=true
//	spring.kitex.tls.cert-file=/etc/certs/server.crt
//	spring.kitex.tls.key-file=/etc/certs/server.key
//
// compatible-unary-middleware is the one native switch bound as a key; it is
// on by default for thrift-generated services, which expect Kitex's generated
// NewServer to add server.WithCompatibleMiddlewareForUnary. The starter builds
// the server itself, so the application sets it here. The tls block is the
// shared one: [NewInstance] turns it into a TLS listener and switches to the
// gonet transport, since the default netpoll transport cannot serve one.
//
// Kitex has no runtime config-file format: its native configuration is
// server.Option values. Apart from the switches above, the starter mirrors
// none of them as Go-Spring keys; they go into the application's [Server]
// bean, which hands them to [NewInstance].
//
// # Building the server
//
// The process requires exactly one [Server] bean, named "kitex"; without one
// the process fails validation. There is no selection key. The bundled
// [NewInstance] is the standard assembly — [Config.ServerOptions] only, no
// service registered — and is not registered as a bean. The application's
// Server bean calls it and registers its services on [Instance.Server], and
// supplies native options when it needs them:
//
//	type apiServer struct{ repo *Repo }
//
//	func (s *apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config, server.WithMiddleware(myMiddleware))
//		if err != nil {
//			return nil, err
//		}
//		return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{repo: s.repo})
//	}
//
//	gs.Provide(func(repo *Repo) Server { return &apiServer{repo} }).Name("kitex")
//
// [Server] owns the full assembly, services and native options included.
// There is one server per process: a process that serves several Kitex
// services registers them all from the one Server bean. The name a Server
// bean is handed is OPAQUE: never branch on it.
//
// # Lifecycle
//
// An unresolvable Addr or an error from the [Server] bean fails at
// construction. Run starts the server after the readiness signal; Kitex binds
// the listener inside Run, so a port conflict surfaces there — except with the
// tls block on, which binds the listener at construction and reports a port
// conflict there. Stop makes Run return.
//
// # Limits worth knowing
//
//   - One server per process. The key family has no instance level.
//   - A port conflict is found at Run time, not at construction, unless the
//     tls block is on (then the listener is bound at construction).
//   - Middleware policy is the application's. The starter installs nothing,
//     not even recovery.
//   - The standard assembly registers no service. What the server serves is
//     what the [Server] bean registers on [Instance.Server].
package StarterKitex

import (
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes: one Kitex server under
	// the spring.kitex family prefix. Kitex holds one Server per process, so
	// there is no instance level: the several services of a process are
	// registered on that one server.
	starter.Component("kitex",
		starter.Kind("kitex"),
		starter.Claims("${spring.kitex}", ""),
		starter.Config[Config](),
	)

	// One gs.Server bean under "${spring.kitex}", built by the [Server] bean
	// named "kitex" and exported so the application never wires the server
	// lifecycle itself. A process with no kitex configuration registers no
	// beans.
	gs.Module(gs.OnProperty("spring.kitex"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		var c Config
		if err := conf.Bind(p, &c, "${spring.kitex}"); err != nil {
			return err
		}
		r.Provide(newServer, gs.IndexArg(0, gs.ContextArg()), gs.IndexArg(1, gs.ValueArg(c)), gs.IndexArg(2, gs.TagArg("kitex"))).
			Name("kitex")
		return nil
	})
}

// newServer builds the gs.Server through the [Server] bean named "kitex".
func newServer(ctx context.Context, c Config, server Server, runtime *inbound.Runtime) (gs.Server, error) {
	instance, err := server.Build(ctx, "kitex", c, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "kitex create server failed")
		return nil, errutil.Explain(err, "kitex: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "kitex: server bean returned a nil instance")
	}
	return NewServerStarter("kitex", instance), nil
}
