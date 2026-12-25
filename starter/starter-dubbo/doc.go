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
// with exactly one configuration path. Each "${spring.dubbo.server.<name>}"
// entry becomes one [ServerStarter] bean, named after the entry and exported
// as a gs.Server.
//
// # Configuration
//
// "${spring.dubbo.global}" points at the process's native dubbogo.yaml. The
// path is required; the starter has no implicit config file.
//
//	spring.dubbo.global.config-file=conf/dubbogo.yaml
//
// The file's dubbo: block is unmarshaled straight into dubbo-go's
// InstanceOptions — no field-by-field translation and no Go-Spring mirror — so
// the application identity, registries, config center, metadata report, metrics,
// otel tracing, TLS, graceful shutdown, logger, provider/consumer defaults and
// protocol tuning are configured exactly as dubbo-go documents them. There is
// no second, code-level hook for these: the file is the one path.
//
// The file must declare application.name. dubbo-go would otherwise default it
// to "dubbo.io", an identity the application never chose.
//
// Each entry supplies the endpoint (addr) and the protocol id, and both are
// required:
//
//	spring.dubbo.server.tri.addr=127.0.0.1:20000
//	spring.dubbo.server.tri.protocol=tri
//
// The entry name is the protocol config ID dubbo-go accepts, and the file's
// protocols:<kind> entry supplies the protocol configuration, so triple
// keep-alive and message-size limits are configuration too.
//
// # Building the server
//
// Every entry requires exactly one [Server] bean, named <name>, and an entry
// without one fails construction. There is no selection key. The starter
// registers no service: the application's Server bean injects the [*Assembly]
// bean, calls [Assembly.NewServer] — the standard assembly on the shared
// instance — and registers its services on [Instance.Native]:
//
//	type apiServer struct {
//		asm  *Assembly
//		repo *Repo
//	}
//
//	func (s *apiServer) Build(ctx context.Context, name string, config ServerConfig, runtime *inbound.Runtime) (*Instance, error) {
//		instance, err := s.asm.NewServer(name, config)
//		if err != nil {
//			return nil, err
//		}
//		return instance, greet.RegisterGreetServiceHandler(instance.Native, &GreetServiceImpl{repo: s.repo})
//	}
//
//	gs.Provide(func(asm *Assembly, repo *Repo) Server { return &apiServer{asm, repo} }).Name("tri")
//
// Because Server is a bean type, it injects whatever the services need.
// Services are registered on Native, so every service-level option —
// group/version, cluster, load balance, retries, serialization, accesslog,
// tps/execute limit, token, auth, filters — is passed at registration time.
//
// Two customization shapes:
//
//   - ADD to the default: inject [*Assembly], call [Assembly.NewServer], then
//     register services on [Instance.Native]. This is the shape above.
//   - REPLACE the server options: the same call with native server.Options,
//     appended after the protocol and provider ones, then register the
//     services on the result.
//
// A server with different services is another Server bean, never a branch on
// the name a Server bean is handed — `scripts/check-driver-name.sh` rejects
// it. The starter wraps the returned [Instance] as the entry's
// [ServerStarter], which owns the lifecycle.
//
// # Clients
//
// The starter provides one process-level *client.Client, built on the same
// instance and therefore from the same native file. dubbo.Instance.NewClient copies
// the file's application, registries, consumer, metrics, otel, TLS and shutdown
// blocks into it, so the consumer side is configured there — consumer.protocol
// defaults to tri, consumer.request-timeout to 3s. The starter mirrors none of
// these as Go-Spring keys.
//
// The application turns that client into typed stubs itself. Every reference is
// one bean, so Dial runs once and the connection is shared:
//
//	gs.Provide(greet.NewGreetService)   // *client.Client is autowired
//
// A reference that needs options of its own supplies a wrapper constructor,
// because reference options are code, not configuration:
//
//	gs.Provide(func(cli *client.Client) (greet.GreetService, error) {
//		return greet.NewGreetService(cli, client.WithProtocol("dubbo"), client.WithRetries(0))
//	})
//
// The starter deliberately does not derive reference beans from configuration:
// Go cannot turn an interface name back into a type, so a config-driven
// reference needs a code generator. Until one exists, the typed constructor is
// the application's one line, and the rule "one bean per reference" keeps the
// reference dialed once instead of once per consumer.
//
// # Lifecycle
//
// An unresolvable addr, an ambiguous protocol match, an unparsable config file
// or an error from the [Server] bean fails at construction. [ServerStarter.Run]
// serves after the readiness signal and returns when Serve fails or
// [ServerStarter.Stop] is called. dubbo-go's *server.Server has no Stop: Serve
// blocks on an unbounded select, and graceful shutdown is driven by dubbo-go's
// own OS signal handler, configured through the file's shutdown: block. Stop
// therefore only makes Run return and lets Go-Spring finish; the listener is
// released when the process exits.
//
// # Limits worth knowing
//
//   - At most one served server per protocol kind. dubbo-go exports its
//     internal health and reflection services into process-global maps keyed by
//     the protocol kind ("tri", "dubbo"), so a second served server on the same
//     kind fails at startup with "service already defined". Servers on
//     different kinds (tri + dubbo) serve side by side.
//   - Provider/consumer config applies to the whole instance. Per-server
//     differentiation is the protocol kind, the registered services and the
//     server.Options a Server bean hands to [Assembly.NewServer]. The same
//     holds for the client: one client, one consumer default protocol; a
//     reference needing another protocol passes client.WithProtocol itself.
//   - *client.Client has no Close. Its lifecycle follows the file's shutdown
//     block and dubbo-go's graceful shutdown, not a starter Destroy hook.
//   - Graceful shutdown is dubbo-go's. Its server constructor installs the
//     signal handler, which runs its own drain steps before exiting; configure
//     it through the file's shutdown: block.
package StarterDubbo
