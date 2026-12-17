package StarterKratosHTTP

import (
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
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

	// The bundled driver is a DEFAULT bean, not a nil fallback: it is registered
	// unconditionally, so the ctor below can require one — under gs the Driver is
	// never nil. Which Driver an instance uses is the config's call: an
	// application that contributes its own names it in the entry's ${driver}
	// key; nothing is displaced implicitly.
	gs.Provide(func() Driver { return DefaultDriver{} }).Name("kratos-http.driver")

	// One gs.Server bean per entry under "${spring.kratos-http}", named
	// "<family>.<name>": a process runs many server families, and a bare
	// instance name would collide across them. It is exported so the
	// application never wires the server lifecycle itself. The family-level
	// `default-driver` is hidden from the binder through a Storage view and
	// reaches the entries as the `driver` tag's default. A process with no
	// kratos-http configuration registers no beans.
	gs.Module(gs.OnProperty("spring.kratos-http"), func(r gs.BeanProvider, p flatten.Storage) error {
		// `${spring.kratos-http:=}`: a baseline that sets default-driver for every
		// app must not fail the apps that have no kratos-http entry at all.
		p = flatten.WithoutMapKeys(p, "spring.kratos-http", []string{"default-driver"})
		return conf.BindEach(p, "${spring.kratos-http:=}", func(name string, c Config) error {
			// The Driver param (index 3) is selected by the entry's ${driver}
			// key: unset → the single Driver bean (an error when more than one
			// is registered — then name the one to use); set → that bean name,
			// and naming a bean that does not exist fails loud.
			r.Provide(newServer,
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg(c.Driver)),
			).Name("kratos-http." + name).As[gs.Server]()
			return nil
		})
	})
}

// newServer is the gs entry: it dispatches to the injected Driver — the
// required assembly Driver bean, which the container always supplies (the
// bundled DefaultDriver is registered unconditionally) — and the driver owns
// the full assembly. See the Driver interface doc.
func newServer(ctx *gs.ContextProvider, name string, c Config, d Driver) (*Server, error) {
	log.Debug(ctx.Context, log.TagAppDef, "creating kratos-http server", func() []log.Field {
		return []log.Field{
			log.String("name", name),
			log.String("addr", c.Addr),
			log.String("driver", c.Driver),
		}
	})

	s, err := d.CreateServer(ctx.Context, name, c)
	if err != nil {
		log.Error(ctx.Context, log.TagAppDef, err, "kratos-http create server failed")
		return nil, errutil.Explain(err, "failed to create kratos-http server")
	}
	if s == nil {
		return nil, errutil.Explain(nil, "kratos-http driver returned a nil server")
	}
	log.Info(ctx.Context, log.TagAppDef, "create kratos-http server success", log.String("addr", c.Addr))
	return s, nil
}
