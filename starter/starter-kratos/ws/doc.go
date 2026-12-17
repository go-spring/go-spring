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
// Package StarterKratosWS runs kratos-transport WebSocket servers as Go-Spring
// starter beans, following kratos' own model: one native transport server and
// one kratos.App per configured entry, and native kratos.Option values for the
// process-wide pieces.
//
// # Configuration
//
// Each "${spring.kratos-ws.<name>}" entry is one server:
//
//	spring.kratos-ws.api.addr=127.0.0.1:8001
//	spring.kratos-ws.api.path=/ws
//	spring.kratos-ws.api.driver=api
//
// [Config] carries only the endpoint and identity: the listen address (the one
// required key), an optional app name, network and the upgrade path. Kratos has
// no runtime config-file format; its native configuration beyond these is
// expressed as code, not as Go-Spring keys.
//
// Several entries in one process are supported. The bean each entry produces
// is named "<family>.<name>" ("kratos-ws.api"): a process runs many server
// families, and an http, grpc or ws entry may share the same instance name, so
// a bare name would collide across families.
//
// WebSocket frames are binary and symmetric on the wire:
// "<4-byte little-endian uint32 messageType><JSON payload>". The starter pins
// kratos-transport to v1.3.1 because that is the version whose binary framing
// both sides agree on.
//
// # Building the server
//
// The starter mounts nothing. It registers the bundled [DefaultDriver] —
// [NewServer] on [Config]: the native transport and the kratos.App carrying
// the service name — unconditionally, and the application provides a [Driver]
// bean that builds on it and mounts its handlers. The entry's ${driver} key
// names the bean (empty = the single Driver bean in the container; a
// family-level spring.kratos-ws.default-driver sets it for every entry):
//
//	type apiDriver struct{ repo *Repo }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
//		s, err := DefaultDriver{}.CreateServer(ctx, name, c)
//		if err != nil {
//			return nil, err
//		}
//		kws.RegisterServerMessageHandler(s.WS(), msgType, d.onMessage)
//		return s, nil
//	}
//
//	gs.Provide(func(repo *Repo) Driver { return &apiDriver{repo} }).Name("api")
//
// The WebSocket transport has no middleware chain: the native server exposes
// message handlers (RegisterServerMessageHandler) and no Use, so a
// cross-cutting concern goes inside the handler or around the transport, not
// between them. Native kratos.Option values for the kratos.App — registries
// (kratos.Registrar), metadata, start/stop hooks — are work inside the driver
// too: it calls [NewServer] with them, then mounts on the result.
// A server with different handlers is another Driver bean, never a branch on
// the name a driver is handed — `scripts/check-driver-name.sh` rejects it.
//
// # Lifecycle
//
// [NewServer] builds the native transport, the kratos.App and the options; an
// error from the [Driver] fails construction. Run starts app.Run after the readiness
// signal; the transport binds the listener there, so a port conflict surfaces
// at Run. Stop signals Run, which tears the App down with app.Stop.
//
// # Limits worth knowing
//
//   - The transport is bare. Policy (recovery, logging, authorization) is the
//     application's, registered inside [Driver].
//   - No TLS key. Kratos-transport expresses TLS as a native option; the
//     starter's config is endpoint and identity only, so TLS is not mirrored as
//     a Go-Spring key.
//   - A port conflict is found at Run, not at construction.
//   - The upgrade handler is registered on the process-global default
//     http.ServeMux by kratos-transport. Two WebSocket entries in one process
//     therefore need distinct paths: the same path panics at construction even
//     when the addresses differ.
package StarterKratosWS
