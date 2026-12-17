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

package StarterDubbo

import (
	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/client"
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
	// each built by the Driver bean its entry's ${driver} key names.
	//
	// The module activates on the family prefix, not on the server prefix: a
	// process that only consumes has no server entry, and it still needs the
	// instance and the client. A process with no dubbo configuration at all
	// registers no beans.
	gs.Module(gs.OnProperty("spring.dubbo"), func(r gs.BeanProvider, p flatten.Storage) error {

		r.Provide(newInstanceBundle, gs.TagArg("${spring.dubbo.global}")).Name("dubbo.bundle")

		// The native instance is the public bean consumers inject. Client-side
		// code derives clients from it with ins.NewClient, which clones the
		// live InstanceOptions internally, so the client side never needs the
		// bundle and never sees opts.
		r.Provide(func(b *instanceBundle) *dubbo.Instance { return b.ins }).Name("dubbo.instance")

		// The assembly is the exported building block of the Driver's REPLACE
		// shape (its own server.Options): the instance plus what the standard
		// server assembly reads from the private bundle. The bundled driver is
		// a DEFAULT bean, not a nil fallback: registered unconditionally, so the
		// server ctor below can require one. Which Driver a server uses is the
		// config's call: an application that contributes its own names it in
		// the entry's ${driver} key; nothing is displaced implicitly.
		r.Provide(func(b *instanceBundle) *Assembly { return &Assembly{b: b} }).Name("dubbo.assembly")
		r.Provide(func(a *Assembly) Driver { return DefaultDriver{A: a} }).Name("dubbo.driver")

		// One client built on the same instance, so the file's registries and
		// consumer defaults apply. Construction does not connect: a process
		// that never dials a typed stub never builds this bean either.
		r.Provide(newClient).Name("dubbo.client")

		// The `:=` default makes an absent table legal: a consumer-only process
		// has no server entries and registers no server beans, instead of
		// failing the bind.
		// `default-driver` is the one family-level key beside the server
		// entries: hidden from the binder through a Storage view, it reaches the
		// entries as the `driver` tag's default.
		p2 := flatten.WithoutMapKeys(p, "spring.dubbo.server", []string{"default-driver"})
		return conf.BindEach(p2, "${spring.dubbo.server:=}", func(name string, c ServerConfig) error {
			// The Driver param (index 3) is selected by this entry's ${driver}
			// key: unset → the single Driver bean (an error when more than one
			// is registered — then name the one to use); set → that bean name,
			// and naming a bean that does not exist fails loud.
			r.Provide(newServer,
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
			).Name(name).As[gs.Server]()
			return nil
		})
	})
}

// instanceBundle keeps the native instance together with the live
// InstanceOptions it was built from. The live pointer matters twice: it already
// includes whatever the file's config-center block overrode, and it is the only
// place the effective provider and protocol configs are visible, because
// dubbo-go's Instance.NewServer does not forward them to the server it builds.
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

// newClient builds the process-level client from the instance. Instance.NewClient
// copies the file's application, registries, consumer, metrics, otel, TLS and
// shutdown blocks into it, so the consumer side is configured exactly as
// dubbo-go documents it — consumer.protocol defaults to tri and
// consumer.request-timeout to 3s. The starter adds no keys of its own and does
// not connect here: the application dials its typed stub on this client, once
// per reference, and a client nothing injects is never built.
func newClient(ins *dubbo.Instance) (*client.Client, error) {
	cli, err := ins.NewClient()
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: create client")
	}
	return cli, nil
}
