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
// The entry's protocol kind keys the server's protocol config, matching what
// dubbogo.yaml writes in protocol-ids; the file's protocols:<kind> entry
// supplies the protocol configuration, so triple keep-alive and message-size
// limits are configuration too.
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
// blocks on an unbounded select, so Stop only makes Run return and lets
// Go-Spring finish; the listener is released when the process exits.
//
// Go-Spring owns process signals and shutdown. Both the server and the client
// are built with dubbo-go's internal signal handler turned off
// (ShutdownConfig.InternalSignal=false, overriding the file's
// shutdown.internal-signal), so dubbo-go never installs its own handler and
// never calls os.Exit. The cost is that dubbo-go's drain steps (deregister,
// the default 3s+3s waits, RejectRequest, destroy protocols, trace flush
// callbacks) do not run; a process that needs a flush or cleanup callback
// calls the dubbo-go callback it needs itself.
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
//   - *client.Client has no Close and *server.Server has no Stop, so dubbo-go
//     connections and protocols are released when the process exits; the
//     starter adds no Destroy hook.
package StarterDubbo

import (
	"context"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/global"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes: one process-level dubbo
	// instance under spring.dubbo.global and one server per entry under
	// spring.dubbo.server. The claims mirror the two bindings exactly: gs-schema
	// checks each bound prefix against a declared claim.
	starter.Component("dubbo",
		starter.Kind("dubbo"),
		starter.Claims("${spring.dubbo.global}", ""),
		starter.Claims("${spring.dubbo.server}", ""),
		starter.Config[GlobalConfig](),
		starter.Config[ServerConfig](),
	)

	// One process-level instance, built once and shared by every server bean
	// and by the client bean, plus one gs.Server bean per
	// "${spring.dubbo.server.<name>}" entry, named after that entry and
	// exported so the application never wires the server lifecycle itself,
	// each built by the Server bean of the same name.
	//
	// The module activates on the family prefix, not on the server prefix: a
	// process that only consumes has no server entry, and it still needs the
	// instance and the client. A process with no dubbo configuration at all
	// registers no beans.
	gs.Module(gs.OnProperty("spring.dubbo"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {

		r.Provide(newInstanceBundle, gs.TagArg("${spring.dubbo.global}")).Name("dubbo.bundle")

		// The native instance is the public bean consumers inject. Client-side
		// code derives clients from it with ins.NewClient, which clones the
		// live InstanceOptions internally, so the client side never needs the
		// bundle and never sees opts.
		r.Provide(func(b *instanceBundle) *dubbo.Instance { return b.ins }).Name("dubbo.instance")

		// The assembly is the standard server assembly the application's Server
		// beans build on: the instance plus what the assembly reads from the
		// private bundle.
		r.Provide(func(b *instanceBundle) *Assembly { return &Assembly{b: b} }).Name("dubbo.assembly")

		// One client built on the same instance, so the file's registries and
		// consumer defaults apply. Construction does not connect: a process
		// that never dials a typed stub never builds this bean either.
		r.Provide(newClient).Name("dubbo.client")

		// A consumer-only process has no server entries and so registers no
		// server beans: an absent table is no entries. The gs.Server bean
		// carries the family prefix so it cannot collide with another family's
		// entry of the same name.
		return conf.BindEach(p, "${spring.dubbo.server}", func(name string, c ServerConfig) error {
			r.Provide(newServer, gs.ContextArg(),
				gs.ValueArg(name),
				gs.ValueArg(c),
				gs.TagArg(name),
			).Name("dubbo." + name)
			return nil
		})
	})
}

// newServer builds the entry's gs.Server through the [Server] bean named after
// the entry.
func newServer(ctx context.Context, name string, c ServerConfig, server Server,
	runtime *inbound.Runtime) (gs.Server, error) {
	instance, err := server.Build(ctx, name, c, runtime)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "dubbo create server failed")
		return nil, errutil.Explain(err, "dubbo: create server")
	}
	if instance == nil {
		return nil, errutil.Explain(nil, "dubbo: server bean returned a nil instance")
	}
	return NewServerStarter(name, instance), nil
}

// instanceBundle keeps the native instance together with the live
// InstanceOptions it was built from. The live pointer matters twice: it already
// includes whatever the file's config-center block overrode, and it is the only
// place the effective provider and protocol configs are visible, because
// dubbo-go's Instance.NewServer forwards protocols (twice) but not provider to
// the server it builds.
//
// It stays unexported on purpose. opts is a compensation for that dubbo-go
// limitation, not a contract: exposing it would freeze the workaround into the
// public API (upstream fixing NewServer's forwarding could no longer drop it),
// and it is a mutable pointer shared with every server construction. Public
// surface is *dubbo.Instance; the bundle is internal.
type instanceBundle struct {
	ins  *dubbo.Instance
	opts *dubbo.InstanceOptions
}

// newInstanceBundle builds the process-level dubbo instance from the global
// block, together with the bundle around it. A bad config file or option stops
// startup. The last option captures the options object dubbo-go builds and
// initializes, so the bundle sees the effective config rather than a re-parse
// of the file.
func newInstanceBundle(c GlobalConfig) (*instanceBundle, error) {
	file, err := loadConfigFile(c.ConfigFile)
	if err != nil {
		return nil, err
	}
	if err := file.validate(); err != nil {
		return nil, err
	}

	// The first option layers the file over the defaults dubbo-go seeds, so the
	// file overrides only what it declares. It cannot report an error, and none
	// is expected: validate decoded the same tree into the same struct type
	// moments earlier, so any malformed input already failed above. The second
	// option is applied last, so it sees the options dubbo-go finished
	// initializing.
	var effectiveOpts *dubbo.InstanceOptions
	ins, err := dubbo.NewInstance(
		func(o *dubbo.InstanceOptions) { _ = file.decode(o) },
		func(o *dubbo.InstanceOptions) { effectiveOpts = o },
	)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: create instance")
	}
	return &instanceBundle{ins: ins, opts: effectiveOpts}, nil
}

// shutdownConfig returns the effective shutdown block with InternalSignal
// forced off. Go-Spring owns the process signal path and shutdown sequence, so
// dubbo-go must not install its own signal handler or call os.Exit; the other
// shutdown fields keep the file's values.
func (b *instanceBundle) shutdownConfig() *global.ShutdownConfig {
	var sd *global.ShutdownConfig
	if b != nil && b.opts != nil {
		sd = b.opts.Shutdown.Clone()
	}
	if sd == nil {
		sd = global.DefaultShutdownConfig()
	}
	off := false
	sd.InternalSignal = &off
	return sd
}

// newClient builds the process-level client from the instance. Instance.NewClient
// copies the file's application, registries, consumer, metrics, otel, TLS and
// shutdown blocks into it, so the consumer side is configured exactly as
// dubbo-go documents it — consumer.protocol defaults to tri and
// consumer.request-timeout to 3s. The starter adds no keys of its own and does
// not connect here: the application dials its typed stub on this client, once
// per reference, and a client nothing injects is never built. The shutdown
// block is overridden only to turn dubbo-go's internal signal handler off.
func newClient(b *instanceBundle) (*client.Client, error) {
	if b == nil || b.ins == nil {
		return nil, errutil.Explain(nil, "dubbo: create client: instance has not been initialized")
	}
	cli, err := b.ins.NewClient(client.SetClientShutdown(b.shutdownConfig()))
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: create client")
	}
	return cli, nil
}
