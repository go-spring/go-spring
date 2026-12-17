// Package echosvr wires an echo server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it provides the Driver bean that builds
// the "api" instance under ${spring.echo.api} (see conf/app.properties) on the
// starter's standard assembly and mounts this service's routes; starter-echo
// owns the native server and drives startup and graceful shutdown. Add routes
// and middleware in the Driver as your service grows.

package echosvr

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
)

// apiDriver is this service's Driver: the standard assembly the starter's
// bundled DefaultDriver builds, then this service's routes on the engine.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterEcho.Config) (*StarterEcho.Server, error) {
	s, err := StarterEcho.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// Health-check endpoint; replace or extend with real routes.
	s.Echo().GET("/ping", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"message": "pong"})
	})
	return s, nil
}

func init() {
	// The starter registers one server bean per ${spring.echo.<name>} entry,
	// built by the Driver bean the entry's ${driver} key names: this one.
	gs.Provide(func() StarterEcho.Driver { return apiDriver{} }).Name("api")
}
