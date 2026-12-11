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

// Package StarterDubbo registers dubbo servers as Go-Spring starter beans. Each
// "${spring.dubbo.<name>}" entry becomes one [Server] bean exported as a
// gs.Server, assembled by the [Driver] the entry's ${driver} key names.
//
// The starter registers no service and installs no interceptor or middleware:
// assembly is the Driver's job. The bundled [DefaultDriver] is the standard
// assembly — a dubbo-go instance named by [Config.Name] with one protocol bound to Addr, and its server — and an application customizes it by providing its own
// Driver bean:
//
//	type apiDriver struct {
//		StarterDubbo.DefaultDriver
//	}
//
//	func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterDubbo.Config) (*StarterDubbo.Server, error) {
//		svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		return svr, greet.RegisterGreetServiceHandler(svr.Dubbo(), &GreetProvider{})
//	}
//
//	func init() {
//		gs.Provide(func() StarterDubbo.Driver { return apiDriver{} }).Name("dubboApiDriver")
//	}
//
// with spring.dubbo.<name>.driver=<bean-name> selecting it for that instance.
//
// Do not add interceptors or policy here: recovery, tracing, metrics, access
// logs, health and governance belong to the application that means them.
//
// Only one server can serve per process: dubbo-go keys service definitions in
// process-global maps and exports its internal health and reflection services
// without a per-instance discriminator, so a second served entry fails with
// "service already defined". The starter still creates one bean per entry; the
// process should configure one served entry.
package StarterDubbo
