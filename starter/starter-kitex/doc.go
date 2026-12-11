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

// Package StarterKitex registers Kitex servers as Go-Spring starter beans. Each
// "${spring.kitex.<name>}" entry becomes one [Server] bean exported as a
// gs.Server, assembled by the [Driver] the entry's ${driver} key names.
//
// The starter registers no service and installs no interceptor or middleware:
// assembly is the Driver's job. The bundled [DefaultDriver] is the standard
// assembly — a bare server.Server built from [Config.ServerOptions] — and an application customizes it by providing its own
// Driver bean:
//
//	type apiDriver struct {
//		StarterKitex.DefaultDriver
//	}
//
//	func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
//		svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		return svr, echoservice.RegisterService(svr.Kitex(), &EchoServiceImpl{})
//	}
//
//	func init() {
//		gs.Provide(func() StarterKitex.Driver { return apiDriver{} }).Name("kitexApiDriver")
//	}
//
// with spring.kitex.<name>.driver=<bean-name> selecting it for that instance.
//
// Do not add interceptors or policy here: recovery, tracing, metrics, access
// logs, health and governance belong to the application that means them.
package StarterKitex
