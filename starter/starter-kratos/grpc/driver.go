package StarterKratosGRPC

import (
	"context"

	"go-spring.org/log"
	"go-spring.org/spring/gs"
)

// Driver interface defines how to build this goframe server — THE extension
// point for customizing server assembly. It is a CONTAINER BEAN: the starter
// registers the bundled [DefaultDriver] unconditionally, and the application
// (or a company / umbrella starter) contributes its own Driver bean — the
// entry's ${driver} key decides which one a server is built through. Because
// a custom driver is a bean, it may inject the beans it needs — the handlers
// its routes call — which an init-time seam could not see.
//
// Every server under ${spring.kratos-grpc} is built through the Driver bean its
// ${driver} key selects. When several Driver beans coexist, each entry
// selects one by name via its ${driver} key (spring.kratos-grpc.<name>.driver =
// <bean-name>); the key may stay empty only while the bundled [DefaultDriver]
// is the sole Driver bean — once the application contributes its own, leaving
// it empty is an ambiguity error that names the candidates — and naming a
// missing bean fails startup. A family-level spring.kratos-grpc.default-driver sets
// the choice once for every entry.
//
// The driver owns the FULL assembly and returns the server ready to serve.
// The bundled [DefaultDriver] is the standard assembly — [NewServer] on
// [Config], nothing mounted — so an application contributes a driver that
// mounts its routes, handlers or services. A driver that needs a different
// native object calls [NewServer] and customizes what it returns; there is no
// second seam.
//
// name is the config entry's key (spring.kratos-grpc.<name>), passed as an argument
// rather than carried on Config — Config stays a pure projection of the entry's
// properties, and the instance name is the map key, not a value in it. name is
// OPAQUE to the driver: use it for logs, errors and labels, and pass it down to
// what it builds — but never branch on it. Per-instance differences belong in
// [Config]; a server with different routes belongs to another Driver bean,
// selected by the entry's ${driver} key.
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard assembly with nothing mounted. It is a bean rather than a nil
// fallback, so under gs the Driver is never nil.
type DefaultDriver struct{}

// CreateServer builds the standard assembly from c and returns it ready to
// serve. A server left on it mounts nothing: every request answers 404 (or
// the protocol's equivalent), visible rather than silent.
func (DefaultDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	s, err := NewServer(name, c)
	if err != nil {
		return nil, err
	}
	log.Debug(ctx, log.TagAppDef, "kratos-grpc server constructed", func() []log.Field {
		return []log.Field{
			log.String("name", name),
			log.String("addr", c.Addr),
			log.String("driver", c.Driver),
		}
	})
	return s, nil
}

var _ gs.Server = (*Server)(nil)
