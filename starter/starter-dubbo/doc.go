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
// Each "${spring.dubbo.server.<name>}" entry becomes one [Server] bean, named
// after the entry, built on the shared instance:
//
//	spring.dubbo.server.tri.addr=127.0.0.1:20000
//	spring.dubbo.server.tri.protocol=tri
//	spring.dubbo.server.tri.driver=tri
//
// The entry supplies the endpoint (addr) and the protocol id (the entry name);
// both addr and protocol are required. The file's protocols:<kind> entry
// supplies the protocol configuration, so triple keep-alive and message-size
// limits are configuration too.
//
// The starter registers no service and installs no interceptor or middleware.
// It registers the bundled [DefaultDriver] — [Assembly.NewServer] on the
// shared instance, nothing registered — and the application provides a
// [Driver] bean that builds on it and registers its services. The entry's
// ${driver} key names the bean (empty = the single Driver bean in the
// container; a family-level spring.dubbo.server.default-driver sets it for
// every server):
//
//	type apiDriver struct{ repo *Repo }
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c ServerConfig) (*Server, error) {
//	type apiDriver struct {
//		asm  *Assembly
//		repo *Repo
//	}
//
//	func (d *apiDriver) CreateServer(ctx context.Context, name string, c ServerConfig) (*Server, error) {
//		s, err := d.asm.NewServer(name, c)
//		if err != nil {
//			return nil, err
//		}
//		return s, greet.RegisterGreetServiceHandler(s.Native(), &GreetServiceImpl{repo: d.repo})
//	}
//
//	gs.Provide(func(asm *Assembly, repo *Repo) Driver { return &apiDriver{asm, repo} }).Name("tri")
//
// A server with different services is another Driver bean, never a branch on
// the name a driver is handed — `scripts/check-driver-name.sh` rejects it. A
// driver that needs native server.Options beyond the standard ones hands them
// to the same [Assembly.NewServer].
//
// # Clients
//
// The starter provides one process-level *client.Client, built on the same
// instance and therefore from the same native file. [Instance.NewClient] copies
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
// # Limits worth knowing
//
//   - At most one served server per protocol kind. dubbo-go exports its
//     internal health and reflection services into process-global maps keyed by
//     the protocol kind ("tri", "dubbo"), so a second served server on the same
//     kind fails at startup with "service already defined". Servers on
//     different kinds (tri + dubbo) serve side by side.
//   - Provider/consumer config applies to the whole instance. Per-server
//     differentiation is the protocol kind and the registered services; there
//     is deliberately no per-server native option hook. The same holds for the
//     client: one client, one consumer default protocol; a reference needing
//     another protocol passes client.WithProtocol itself.
//   - *client.Client has no Close. Its lifecycle follows the file's shutdown
//     block and dubbo-go's graceful shutdown, not a starter Destroy hook.
//   - Graceful shutdown is dubbo-go's. Its server constructor installs the
//     signal handler, which runs its own drain steps before exiting; configure
//     it through the file's shutdown: block.
package StarterDubbo
