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

// Package StarterDubbo registers dubbo-go servers as Go-Spring starter beans,
// following dubbo-go's own model: ONE process-level instance and MANY servers,
// with exactly one configuration path.
//
// # Configuration
//
// "${spring.dubbo.global}" names the application and optionally points at a
// native dubbogo.yaml:
//
//	spring.dubbo.global.name=greeter
//	spring.dubbo.global.config-file=conf/dubbogo.yaml
//
// The file's dubbo: block is unmarshaled straight into dubbo-go's
// InstanceOptions — no field-by-field translation and no Go-Spring mirror — so
// registries, config center, metadata report, metrics, otel tracing, TLS,
// graceful shutdown, logger, provider/consumer defaults and protocol tuning are
// configured exactly as dubbo-go documents them. There is no second, code-level
// hook for these: the file is the one path.
//
// Each "${spring.dubbo.server.<name>}" entry becomes one [Server] bean, named
// dubbo.<name>, built on the shared instance:
//
//	spring.dubbo.server.tri.addr=127.0.0.1:20000
//	spring.dubbo.server.tri.protocol=tri     # default
//	spring.dubbo.server.tri.register-func=triRegister
//
// The entry supplies the endpoint (addr) and the protocol id (the entry name);
// the file's protocols:<kind> entry supplies the protocol configuration, so
// triple keep-alive and message-size limits are configuration too.
//
// The starter registers no service and installs no interceptor or middleware.
// The application provides a [RegisterFunc] bean, called once per server with
// that server's name; the entry's ${register-func} key selects it by explicit
// config (empty = the single RegisterFunc bean in the container). One bean can
// serve every server when its function dispatches on the name:
//
//	gs.Provide(func(repo *Repo) StarterDubbo.RegisterFunc {
//		return func(name string, s *server.Server) error {
//			return greet.RegisterGreetServiceHandler(s, &GreetServiceImpl{repo: repo})
//		}
//	})
//
// Consumers are not managed by the starter: an application bean that needs a
// client injects the process-level *dubbo.Instance and calls NewClient on it,
// which reuses the file's registries and consumer: defaults.
//
// # Limits worth knowing
//
//   - At most one served server per protocol kind. dubbo-go exports its
//     internal health and reflection services into process-global maps keyed by
//     the protocol kind ("tri", "dubbo"), so a second served server on the same
//     kind fails at startup with "service already defined". Servers on
//     different kinds (tri + dubbo) serve side by side.
//   - Provider/consumer config applies to the whole instance. Per-server
//     differentiation is the protocol kind and the registered services; there
//     is deliberately no per-server native option hook.
//   - Graceful shutdown is dubbo-go's. NewServer installs dubbo-go's signal
//     handler, which runs its own drain steps before exiting; configure it
//     through the file's shutdown: block.
package StarterDubbo
