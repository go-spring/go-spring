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

// Package StarterGoFrameHTTP registers goframe HTTP servers as Go-Spring starter beans. Each
// "${spring.goframe-http.<name>}" entry becomes one [Server] bean exported as a
// gs.Server, assembled by the [Driver] the entry's ${driver} key names.
//
// The starter mounts no route and registers no service: assembly is the
// Driver's job. The bundled [DefaultDriver] is the standard assembly — a bare *ghttp.Server named by [Config.Name] on Addr, with no route group and no middleware —
// and an application customizes it by providing its own Driver bean:
//
//	type apiDriver struct {
//		StarterGoFrameHTTP.DefaultDriver
//	}
//
//	func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
//		svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		svr.HTTP().Group("/api", register)
//		return svr, nil
//	}
//
//	func init() {
//		gs.Provide(func() StarterGoFrameHTTP.Driver { return apiDriver{} }).Name("apiDriver")
//	}
//
// with spring.goframe-http.<name>.driver=<bean-name> selecting it for that instance.
//
// Do not add middleware or policy here: recovery, tracing, metrics, access
// logs, health and governance belong to the application that means them.
package StarterGoFrameHTTP
