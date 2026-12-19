// Package echosvr wires an echo server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it provides the Server bean that builds
// the "api" instance under ${spring.echo.api} (see conf/app.properties) on the
// starter's standard assembly and mounts this service's routes; starter-echo
// owns the native server and drives startup and graceful shutdown. Add routes
// and middleware in the Server bean as your service grows.

package echosvr

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
)

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then this service's routes on the engine.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterEcho.Config, runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
	s, err := StarterEcho.NewInstance(config)
	if err != nil {
		return nil, err
	}
	// Health-check endpoint; replace or extend with real routes.
	s.Echo.GET("/ping", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"message": "pong"})
	})
	return s, nil
}

func init() {
	// The starter registers one server bean per ${spring.echo.<name>} entry,
	// built by the Server bean named after the entry: this one.
	gs.Provide(func() StarterEcho.Server { return apiServer{} }).Name("api")
}
