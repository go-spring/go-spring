// Package hertzsvr wires a hertz server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it provides the Driver bean that builds
// the "api" instance under ${spring.hertz.api} (see conf/app.properties) on the
// starter's standard assembly and mounts this service's routes; starter-hertz
// owns the native server and drives startup and graceful shutdown. Add routes
// and middleware in the Driver as your service grows.

package hertzsvr

import (
	"context"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	"go-spring.org/spring/gs"
	StarterHertz "go-spring.org/starter-hertz"
)

// apiDriver is this service's Driver: the standard assembly the starter's
// bundled DefaultDriver builds, then this service's routes on the engine.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterHertz.Config) (*StarterHertz.Server, error) {
	s, err := StarterHertz.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// Health-check endpoint; replace or extend with real routes.
	s.Hertz().GET("/ping", func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, map[string]string{"message": "pong"})
	})
	return s, nil
}

func init() {
	// The starter registers one server bean per ${spring.hertz.<name>} entry,
	// built by the Driver bean the entry's ${driver} key names: this one.
	gs.Provide(func() StarterHertz.Driver { return apiDriver{} }).Name("api")
}
