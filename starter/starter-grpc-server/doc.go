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

// Package StarterGRPCServer registers gRPC servers as Go-Spring starter beans.
// Each "${spring.grpc.<name>}" entry becomes one [Server] bean exported as a
// gs.Server. The starter registers the bundled [DefaultDriver] — the standard
// assembly of a bare *grpc.Server with [Config.ServerOptions] applied (sizes,
// keepalive, TLS) — and mounts no service; the application contributes a
// Driver bean that registers its services:
//
//	type apiDriver struct{ svc *EchoService }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		s, err := DefaultDriver{}.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		proto.RegisterEchoServiceServer(s.GRPC(), d.svc)
//		return s, nil
//	}
//
//	gs.Provide(func(svc *EchoService) Driver { return &apiDriver{svc} }).Name("api")
//
// [Driver] is the one code seam, and it owns the full assembly. Services can
// be registered until Serve starts, so the ADD shape above covers them; a
// driver that adds interceptors or other grpc.ServerOptions calls
// [Config.ServerOptions], appends its own, builds the *grpc.Server and wraps
// it with [NewServer] (REPLACE). Do not add policy in the starter — recovery,
// tracing, metrics, access logs, health and governance belong to the
// application's Driver, which means them. Never branch on the name a driver
// is handed — a server with different services is another Driver bean,
// selected by the entry's ${driver} key. An entry that resolves to
// [DefaultDriver] comes up with no service registered.
package StarterGRPCServer
