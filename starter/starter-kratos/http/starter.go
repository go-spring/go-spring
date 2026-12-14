package StarterKratosHTTP

import (
	"github.com/go-kratos/kratos/v2"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes: one server instance per
	// entry under the kratos-http family prefix.
	starter.Component("kratos-http",
		starter.Kind("kratos-http"),
		starter.Claims("${spring.kratos-http}", ""),
		starter.Config[Config](),
	)

	// The optional construction seam: a no-op default that an application bean
	// of the same type replaces (registries, global middleware).
	gs.Provide(func() OptionsFunc {
		return func(Config) ([]kratos.Option, error) { return nil, nil }
	}).Condition(gs.OnMissingBean[OptionsFunc]()).Caller(1)

	// One gs.Server bean per entry under "${spring.kratos-http}", named
	// "<family>.<name>": a process runs many server families, and an http,
	// grpc or ws entry may share the same instance name, so the bare name would
	// collide across families. Exported so the application never wires the
	// server lifecycle itself.
	//
	// The RegisterFunc is required: a configured entry without one fails at
	// dependency resolution instead of silently serving nothing. A process with
	// no kratos-http configuration registers no beans.
	gs.Module(gs.OnProperty("spring.kratos-http"), func(r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.kratos-http}", func(name string, c Config) error {
			// The RegisterFunc (index 3) is selected by this entry's
			// ${register-func} key: unset → the single RegisterFunc bean (an error
			// when more than one is registered — then name the one to use); set →
			// that bean name, and naming a bean that does not exist fails loud.
			r.Provide(newServer,
				gs.IndexArg(0, gs.ValueArg(name)),
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.RegisterFunc)),
			).Name("kratos-http." + name).As[gs.Server]().Caller(1)
			return nil
		})
	})
}
