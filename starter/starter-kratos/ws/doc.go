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
//	spring.kratos-ws.api.register-func=apiRegister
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
// # Registering handlers
//
// The starter registers no handler. The application must provide a
// [RegisterFunc] bean, called once per entry with that entry's name; a
// configured entry without one fails at dependency resolution instead of
// silently serving nothing. The entry's ${register-func} key selects the bean
// by explicit config (empty = the single RegisterFunc bean in the container):
//
//	gs.Provide(func() StarterKratosWS.RegisterFunc {
//		return func(name string, s *StarterKratosWS.Server) error {
//			kws.RegisterServerMessageHandler(s.WS(), msgType, handler)
//			return nil
//		}
//	})
//
// One bean may serve every entry when its function dispatches on name.
//
// # Native app options
//
// [OptionsFunc] contributes native kratos.Option values to the kratos.App:
// registries (kratos.Registrar), metadata, start/stop hooks and the like. The
// starter registers a no-op default; an application bean of the same type
// replaces it (OnMissingBean). An error stops construction.
//
// # Lifecycle
//
// newServer builds the native transport, the kratos.App and the options, then
// hands the live server to [RegisterFunc]. An OptionsFunc error or a
// registration error fails construction. Run starts app.Run after the readiness
// signal; the transport binds the listener there, so a port conflict surfaces
// at Run. Stop signals Run, which tears the App down with app.Stop.
//
// # Limits worth knowing
//
//   - The transport is bare. Policy (recovery, logging, authorization) is the
//     application's, registered inside [RegisterFunc].
//   - No TLS key. Kratos-transport expresses TLS as a native option; the
//     starter's config is endpoint and identity only, so TLS is not mirrored as
//     a Go-Spring key.
//   - A port conflict is found at Run, not at construction.
//   - The upgrade handler is registered on the process-global default
//     http.ServeMux by kratos-transport. Two WebSocket entries in one process
//     therefore need distinct paths: the same path panics at construction even
//     when the addresses differ.
package StarterKratosWS
