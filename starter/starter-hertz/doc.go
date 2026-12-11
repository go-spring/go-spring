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

// Package StarterHertz registers Hertz servers as Go-Spring starter beans. Each
// "${spring.hertz.<name>}" entry becomes one [Server] bean exported as a
// gs.Server, assembled by the [Driver] the entry's ${driver} key names.
//
// The starter mounts no routes and no middleware: assembly, routes included,
// is the Driver's job. The bundled [DefaultDriver] is the standard assembly —
// — a bare engine built from [Config] — and an
// application customizes it by providing its own Driver bean:
//
//	type apiDriver struct{ StarterHertz.DefaultDriver }
//
//	func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterHertz.Config) (*StarterHertz.Server, error) {
//		svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		svr.Hertz().GET("/ping", ping)
//		return svr, nil
//	}
//
//	func init() {
//		gs.Provide(func() StarterHertz.Driver { return apiDriver{} }).Name("apiDriver")
//	}
//
// with spring.hertz.<name>.driver=apiDriver selecting it for that instance.
//
// Do not add middleware or policy here: recovery, tracing, request IDs, CORS
// and the like belong to the application that means them.
package StarterHertz
