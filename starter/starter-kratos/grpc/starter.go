package StarterKratosGRPC

import (
	"github.com/go-kratos/kratos/v2"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes: one server instance per
	// entry under the kratos-grpc family prefix.
	starter.Component("kratos-grpc",
		starter.Kind("kratos-grpc"),
		starter.Claims("${spring.kratos-grpc}", ""),
		starter.Config[Config](),
	)

	// The optional construction seam: a no-op default that an application bean
	// of the same type replaces (registries, global middleware).
	gs.Provide(func() OptionsFunc {
		return func(Config) ([]kratos.Option, error) { return nil, nil }
	}).Condition(gs.OnMissingBean[OptionsFunc]()).Caller(1)

	// One gs.Server bean per entry under "${spring.kratos-grpc}", named
	// "<family>.<name>" (a process runs many server families, and the bare
	// instance name would collide across them), exported so the
	// application never wires the server lifecycle itself. A server bean exists
	// only when the application contributes a [RegisterFunc]: without one there
	// is nothing to serve.
	gs.Module(gs.OnProperty("spring.kratos-grpc"), func(r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.kratos-grpc}", func(name string, c Config) error {
			// The RegisterFunc (index 2) is selected by this entry's
			// ${register-func} key: unset → the single RegisterFunc bean (an error
			// when more than one is registered — then name the one to use); set →
			// that bean name, and naming a bean that does not exist fails loud.
			r.Provide(NewServer,
				gs.IndexArg(0, gs.ValueArg(name)),
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.RegisterFunc)),
			).Condition(gs.OnBean[RegisterFunc]()).Name("kratos-grpc." + name).As[gs.Server]().Caller(1)
			return nil
		})
	})
}
