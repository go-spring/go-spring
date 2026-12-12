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

// Package StarterKitex runs one Kitex server as a Go-Spring starter bean. The
// server is configured by ${spring.kitex} and exported as a gs.Server so the
// application never wires its lifecycle.
//
// The starter registers no service and installs no interceptor or middleware:
// two beans own those. A [RegisterFunc] registers the application's services
// on the native server and is REQUIRED — without it there is no server bean at
// all. An [OptionsFunc] returns native server.Option values and is OPTIONAL:
// the starter supplies a no-op default through gs.OnMissingBean, and an
// application that needs TLS, a registry, tracing, a suite or middleware
// contributes its own.
//
//	type echoServer struct{}
//
//	func (echoServer) Register(s server.Server) error {
//		return echoservice.RegisterService(s, &EchoServiceImpl{})
//	}
//
//	func init() {
//		gs.Provide(func() StarterKitex.RegisterFunc {
//			return echoServer{}.Register
//		}).Caller(1)
//		gs.Provide(func() StarterKitex.OptionsFunc {
//			return func(StarterKitex.Config) ([]server.Option, error) {
//				return []server.Option{server.WithMiddleware(myMiddleware)}, nil
//			}
//		}).Caller(1)
//	}
//
// with spring.kitex.addr=:8888 in the application's configuration.
//
// Do not add interceptors or policy here: recovery, tracing, metrics, access
// logs, health and governance belong to the application that means them.
package StarterKitex
