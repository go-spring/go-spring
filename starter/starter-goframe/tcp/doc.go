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
// # Registering the handler
//
// The starter binds no handler. The application must provide a [RegisterFunc]
// bean, called once per entry with that entry's name; a configured entry
// without one fails at startup instead of silently serving nothing:
//
//	gs.Provide(func() StarterGoFrameTCP.RegisterFunc {
//		return func(name string, s *StarterGoFrameTCP.Server) error {
//			s.TCP().SetHandler(func(conn *gtcp.Conn) { ... })
//			return nil
//		}
//	})
//
// The entry's ${register-func} key selects the bean by explicit config (empty
// = the single RegisterFunc bean in the container). One bean can serve every
// entry when its function dispatches on the name it is handed.
//
// # Lifecycle
//
// An error from [RegisterFunc] is a construction error. gtcp.Server.Run is
// blocking and owns the accept loop, so Run starts it in a goroutine after the
// readiness signal and reports a bind failure as a Run error. Stop closes the
// listener, which ends the accept loop; Run then returns nil.
//
// # Limits worth knowing
//
//   - Shutdown closes the listener only. Established connections stay open until
//     the handler returns and closes its *gtcp.Conn, which the handler owns.
//   - No policy is built in. Framing, timeouts, keep-alives and error replies
//     belong to the application's RegisterFunc.
package StarterGoFrameTCP
