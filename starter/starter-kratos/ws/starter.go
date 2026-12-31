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

// Package StarterKratosWS runs kratos-transport WebSocket servers as
// Go-Spring starter beans, following kratos' own model: one native transport
// server and one kratos.App per configured entry. Each
// "${spring.kratos-ws.<name>}" entry becomes one [ServerStarter] bean,
// exported as a gs.Server named "kratos-ws.<name>".
//
// # Configuration
//
// Each entry supplies the listen address; every other key has a default:
//
//	spring.kratos-ws.api.addr=127.0.0.1:8001
//	spring.kratos-ws.api.path=/ws
//
// [Config] carries the endpoint and identity: the listen address, the kratos
// app name, the listen network and the upgrade path, plus the shared tls block
// (spring.kratos-ws.<name>.tls.*), off by default; enabled, [NewInstance]
// builds the server certificate pair from cert-file and key-file and hands it
// to kws.WithTLSConfig.
//
// Every entry requires exactly one [Server] bean, named after the entry:
// spring.kratos-ws.api is served by the bean named "api", and an entry without
// one fails construction. There is no selection key. The bundled [NewInstance]
// is the standard assembly — the native transport server and the kratos.App
// carrying the service name — and binds no handler; it is not registered as a
// bean. The application's Server bean calls it and binds its handlers on what
// comes back:
//
//	type apiServer struct{}
//
//	func (apiServer) Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := NewInstance(config)
//		if err != nil {
//			return nil, err
//		}
//		ws := instance.WS
//		kws.RegisterServerMessageHandler(ws, msgType, func(sessionID kws.SessionID, req *map[string]string) error {
//			return ws.SendMessage(sessionID, msgType, req)
//		})
//		return instance, nil
//	}
//
//	gs.Provide(func() Server { return apiServer{} }).Name("api")
//
// The starter wraps the returned [Instance] as the entry's [ServerStarter],
// which owns the lifecycle.
//
// WebSocket frames are binary and symmetric on the wire:
// "<4-byte little-endian uint32 messageType><JSON payload>". The starter pins
// kratos-transport to v1.3.1 because that is the version whose binary framing
// both sides agree on.
//
// # Building the server
//
// [Server] is the one code seam, and it owns the full assembly. Handlers are
// bound on the native transport server [Instance.WS] with
// kws.RegisterServerMessageHandler. The WebSocket transport has no middleware
// chain: the native server exposes message handlers and no Use, so a
// cross-cutting concern goes inside the handler or around the transport, not
// between them. Native kratos.Option values for the kratos.App — a registry
// (kratos.Registrar), metadata, start/stop hooks — exist only when the app is
// built, so a Server bean that needs them calls [NewInstance] with them, then
// binds on the result. The lifecycle contract is the starter's:
// [ServerStarter.Run] starts the app after the ready signal, [ServerStarter.Stop]
// tears it down. Do not add policy in the starter: recovery, logging,
// authorization and the like belong to the application's Server bean, which
// means them. Never branch on the name a Server bean is handed — a server with
// different handlers is another Server bean, named after its own entry.
//
// # Lifecycle
//
// An error from the [Server] bean fails at construction. [ServerStarter.Run]
// starts app.Run after the readiness signal; the transport binds the listener
// there, so a port conflict surfaces at Run. [ServerStarter.Stop] signals Run,
// which tears the App down with app.Stop.
//
// # Limits worth knowing
//
//   - The transport is bare. Policy (recovery, logging, authorization) is the
//     application's, bound inside its Server bean.
//   - TLS is the shared tls block and nothing more. Go-Spring does not expose
//     kratos-transport's native options as keys; a Server bean that needs one
//     builds the transport with kws.NewServer itself.
//   - A port conflict is found at Run, not at construction.
//   - The upgrade handler is registered on the process-global default
//     http.ServeMux by kratos-transport. Two WebSocket entries in one process
//     therefore need distinct paths: the same path panics at construction even
//     when the addresses differ.
package StarterKratosWS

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
	starter.Component("kratos-ws",
		starter.Kind("kratos-ws"),
		starter.Claims("${spring.kratos-ws}", ""),
		starter.Config[Config](),
	)

	// One server bean per configured entry, built by the [Server] bean of
	// the same name.
	gs.Module(gs.OnProperty("spring.kratos-ws"), func(ctx context.Context, provider gs.BeanProvider, storage flatten.Storage) error {
		return conf.BindEach(storage, "${spring.kratos-ws}", func(name string, config Config) error {
			provider.Provide(newServer, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(config)),
				gs.IndexArg(3, gs.TagArg(name)),
			).Name("kratos-ws." + name)
			return nil
		})
	})
}

// newServer builds the entry's gs.Server through the [Server] bean named after
// the entry.
func newServer(ctx context.Context, name string, config Config, server Server,
	runtime *inbound.Runtime) (gs.Server, error) {
	instance, err := server.Build(ctx, name, config, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "kratos-ws create server failed")
		return nil, errutil.Explain(err, "kratos-ws: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "kratos-ws: server bean returned a nil instance")
	}
	return NewServerStarter(name, instance), nil
}
