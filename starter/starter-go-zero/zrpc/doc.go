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

// Package StarterGoZeroZRPC registers go-zero zrpc servers as Go-Spring starter beans. Each
// "${spring.go-zero-zrpc.<name>}" entry becomes one [Server] bean exported as a
// gs.Server, assembled by the [Driver] the entry's ${driver} key names.
//
// The starter mounts no route and registers no service: assembly is the
// Driver's job. The bundled [DefaultDriver] is the standard assembly — a bare *zrpc.RpcServer built from [Config.RpcServerConf], with no register callback —
// and an application customizes it by providing its own Driver bean:
//
//	type apiDriver struct {
//		StarterGoZeroZRPC.DefaultDriver
//	}
//
//	func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
//		// REPLACE: zrpc has no registration handle, so a serving server is
//		// built here, with the register callback in hand.
//		conf := c.RpcServerConf()
//		svr := zrpc.MustNewServer(conf, func(s *grpc.Server) {
//			pb.RegisterYourServiceServer(s, &YourServiceImpl{})
//		})
//		return StarterGoZeroZRPC.NewServer(c, svr), nil
//	}
//
//	func init() {
//		gs.Provide(func() StarterGoZeroZRPC.Driver { return apiDriver{} }).Name("apiDriver")
//	}
//
// with spring.go-zero-zrpc.<name>.driver=<bean-name> selecting it for that instance.
//
// The starter binds only driver, addr and name. Everything else the native
// RpcServerConf carries — the etcd registry (Etcd), timeouts, auth,
// middlewares and the go-zero tracing/metrics agents — is set in the Driver.
//
// Do not add middleware or policy here: recovery, tracing, metrics, access
// logs, health and governance belong to the application that means them.
package StarterGoZeroZRPC
