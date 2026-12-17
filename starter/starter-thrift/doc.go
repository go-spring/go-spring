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

// Package StarterThrift registers Thrift servers as Go-Spring starter beans.
// Each "${spring.thrift.<name>}" entry becomes one [Server] bean exported as a
// gs.Server. The starter owns the listener and wire settings ([Config]) and
// registers the bundled [DefaultDriver] — the standard assembly with no
// processor bound; the application supplies a [Driver] bean that binds its
// processor:
//
//	type apiDriver struct{ svc *EchoService }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		s, err := DefaultDriver{}.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		s.SetProcessor(proto.NewEchoServiceProcessor(d.svc))
//		return s, nil
//	}
//
//	gs.Provide(func(svc *EchoService) Driver { return &apiDriver{svc} }).Name("api")
//
// [Driver] is the one code seam. The native TSimpleServer is built in Run from
// Config, so there is nothing to replace beyond the processor: a driver binds
// its own, optionally decorating one through [Server.Processor] /
// [Server.SetProcessor]. Do not add interceptors or policy here: recovery,
// tracing, metrics, access logs, health and governance belong to the
// application's Driver, which means them. Never branch on the name a driver is
// handed — a server serving a different processor is another Driver bean,
// selected by the entry's ${driver} key. A server left on [DefaultDriver] has
// no processor and refuses to serve.
package StarterThrift
