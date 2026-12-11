package StarterKratosHTTP

import (
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes: one server instance per
	// entry under the gin family prefix.
	starter.Component("kratos-http",
		starter.Kind("kratos-http"),
		starter.Claims("${spring.kratos-http}", ""),
		starter.Config[Config](),
	)
	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver is
	// never nil. Which Driver an instance uses is the config's call: an application
	// that contributes its own names it in the entry's ${driver} key; nothing is
	// displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Caller(1)

	// One gs.Server bean per entry under "${spring.kratos-http}", named
	// "<family>.<name>" (a process runs many server families, and the bare
	// instance name would collide across them), exported so the
	// application never wires the server lifecycle itself.
	gs.Module(gs.OnProperty("spring.kratos-http"), func(r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.kratos-http}", func(name string, c Config) error {
			// This ctor is the gs entry: it dispatches to the injected Driver, which owns
			// the whole assembly, routes included. The Driver param (index 3) is selected
			// by the entry's ${driver} key: unset → the single Driver bean (an error when
			// more than one is registered — then name the one to use); set → that bean
			// name, and naming a bean that does not exist fails loud.
			r.Provide(newServer,
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
			).Name("kratos-http." + name).As[gs.Server]().Caller(1)
			return nil
		})
	})
}

// newServer is the gs entry: it hands the instance's name and bound Config to
// the injected Driver and returns the Server that driver assembled, complete.
// See the Driver interface doc for the assembly contract and the two
// customization shapes.
func newServer(ctx *gs.ContextProvider, name string, c Config, d Driver) (*Server, error) {
	return d.CreateServer(ctx.Context, name, c)
}
