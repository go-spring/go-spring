package StarterKratosWS

import (
	"context"

	"github.com/go-kratos/kratos/v2"
	kws "github.com/tx7do/kratos-transport/transport/websocket"
	"go-spring.org/log"
)

// Driver interface defines how to assemble one kratos WebSocket instance — THE
// extension point, and the only place service registration and native options
// live: the starter registers nothing. It is a CONTAINER BEAN: the starter
// registers the bundled [DefaultDriver] unconditionally, and an application may
// contribute its own Driver bean — the entry's ${driver} key decides which one
// an instance uses. Because a custom driver is a bean, it may inject the
// handlers and beans it needs at wiring time.
//
// Every instance under ${spring.kratos-ws} is built through a Driver.
// When several Driver beans coexist, each instance selects one by name via its
// ${driver} key (spring.kratos-ws.<name>.driver = <bean-name>); the key
// may stay empty only while the bundled [DefaultDriver] is the sole Driver bean
// — once the application contributes its own, leaving it empty is an ambiguity
// error that names the candidates — and naming a missing bean fails startup.
// name is the instance's own name, so one driver serving several instances can
// tell them apart.
//
// The driver owns the FULL assembly and returns the [Server] complete — the
// native server with its services registered. The bundled [DefaultDriver] is
// the standard assembly: a bare transport server built from [Config.ServerOptions], served by a kratos.App carrying only the service name. Two customization shapes:
//
//   - ADD to the default: call [DefaultDriver.CreateServer] (or embed
//     DefaultDriver), then register services on `Server.WS()`.
//

//   - REPLACE: call [Config.ServerOptions], append your own, build the transport server and a kratos.App with the app options you mean, and return them through [NewServer]
//
// It returns an error when assembly fails, at construction instead of at
// startup.
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard assembly with nothing registered.
type DefaultDriver struct{}

// CreateServer builds the native server from c.
func (DefaultDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	srv := kws.NewServer(c.ServerOptions()...)
	app := kratos.New(kratos.Name(c.Name), kratos.Server(srv))
	log.Debug(ctx, log.TagAppDef, "create kratos WebSocket server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return NewServer(c, srv, app), nil
}
