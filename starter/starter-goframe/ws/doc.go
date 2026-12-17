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
// Package StarterGoFrameWS registers goframe WebSocket servers as Go-Spring
// starter beans. Each ${spring.goframe-ws.<name>} entry becomes one [Server]
// bean exported as a gs.Server. The underlying server is the same *ghttp.Server
// the http sibling uses; only the key family and bean namespace differ.
//
// # Configuration
//
// Each entry binds only the endpoint and identity:
//
//	spring.goframe-ws.api.addr=127.0.0.1:8002
//	spring.goframe-ws.api.name=goframe-ws-api
//
// addr is required. name is the goframe server name and must be unique among
// the goframe HTTP servers in the process: ghttp keeps its *ghttp.Server
// instances in a named registry, so two entries sharing a name are the same
// server, even across the http and ws sub-packages. The server bean is named
// "goframe-ws.<name>"; the family prefix keeps it distinct from an http bean
// with the same instance name.
//
// # Building the server
//
// The starter mounts nothing. It registers the bundled [DefaultDriver] —
// [NewServer] on [Config] — unconditionally, and the application provides a
// [Driver] bean that builds on it and mounts its WebSocket routes. The entry's
// ${driver} key names the bean (empty = the single Driver bean in the
// container; a family-level spring.goframe-ws.default-driver sets it for every
// entry):
//
//	type apiDriver struct{ svc *Handler }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		s, err := DefaultDriver{}.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		s.WS().BindHandler("/ws", handler)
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
// An error from the [Driver] is a construction error. Run starts the server
// after the readiness signal; ghttp binds its listener there, not at
// construction. Stop calls the native Shutdown, draining in-flight requests,
// and Run then returns nil.
//
// # Limits worth knowing
//
//   - name is shared with the http sub-package. Both build *ghttp.Server, so a
//     ws entry and an http entry with the same name are the same server.
//   - Service registration rides on ghttp. The ws server is a *ghttp.Server,
//     so gsvc.SetRegistry before construction registers it like any HTTP
//     server (see http/examples/naming-etcd); a client resolves the name with
//     the registry's Search and dials the endpoint itself — gclient's
//     discovery middleware is HTTP-only.
//   - No policy is built in. Upgrade rules, origin checks, heartbeats and
//     framing belong to the application's Driver.
package StarterGoFrameWS
