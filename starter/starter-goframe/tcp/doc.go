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
//
// Package StarterGoFrameTCP registers goframe raw-TCP servers as Go-Spring
// starter beans. Each ${spring.goframe-tcp.<name>} entry becomes one [Server]
// bean exported as a gs.Server.
//
// # Configuration
//
// Each entry binds only the endpoint and identity:
//
//	spring.goframe-tcp.api.addr=127.0.0.1:8003
//	spring.goframe-tcp.api.name=goframe-tcp-api
//
// addr is required. name is passed to gtcp.NewServer. The server bean is named
// "goframe-tcp.<name>". The family prefix is deliberate: one process may run
// http, grpc, tcp and ws entries that share an instance name, and the prefix
// keeps their beans distinct.
//
// # Building the server
//
// The starter mounts nothing. It registers the bundled [DefaultDriver] —
// [NewServer] on [Config] — unconditionally, and the application provides a
// [Driver] bean that builds on it and mounts its handler. The entry's
// ${driver} key names the bean (empty = the single Driver bean in the
// container; a family-level spring.goframe-tcp.default-driver sets it for every
// entry):
//
//	type apiDriver struct{ svc *Handler }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		s, err := DefaultDriver{}.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		s.TCP().BindHandler("/", handler)
//		return s, nil
//	}
//
//	gs.Provide(func(svc *Handler) Driver { return &apiDriver{svc} }).Name("api")
//
// A server with different routes is another Driver bean, never a branch on the
// name a driver is handed — `scripts/check-driver-name.sh` rejects it.
//
// # Lifecycle
//
// An error from the [Driver] is a construction error. gtcp.Server.Run is
// blocking and owns the accept loop, so Run starts it in a goroutine after the
// readiness signal and reports a bind failure as a Run error. Stop closes the
// listener, which ends the accept loop; Run then returns nil.
//
// # Limits worth knowing
//
//   - Shutdown closes the listener only. Established connections stay open until
//     the handler returns and closes its *gtcp.Conn, which the handler owns.
//   - No service registration is built in. ghttp and grpcx snapshot gsvc's
//     registry when a server is constructed; gtcp does not, so the application
//     registers by hand — and owns the two orderings the others hide: bind
//     before Register (poll the listen address once Run has started, so a
//     consumer never resolves a port that is not open yet) and Deregister
//     before Close (so a consumer never resolves an instance whose listener is
//     going away). Publish an explicit endpoint: gtcp does not detect a public
//     IP the way ghttp's registration path does. The pattern is to wrap Server
//     in the application's own gs.Server bean and do both around Run and Stop.
//   - No policy is built in. Framing, timeouts, keep-alives and error replies
//     belong to the application's Driver.
package StarterGoFrameTCP
