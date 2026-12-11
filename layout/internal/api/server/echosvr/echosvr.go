// Package echosvr wires a echo server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it provides the Driver bean that
// assembles the "api" instance under ${spring.echo.api} (see conf/app.properties)
// and mounts a health-check route on the engine; starter-echo owns the native server and drives
// startup and graceful shutdown. Add routes and middleware in the Driver as
// your service grows.

package echosvr

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
)

func init() {
	// The starter registers one server bean per ${spring.echo.<name>} entry and
	// mounts nothing: this package provides the Driver that assembles the
	// "api" instance and registers this service's routes on its engine.
	gs.Provide(func() StarterEcho.Driver { return apiDriver{} }).Name("echoApiDriver").Caller(1)
}

// apiDriver adds this service's routes to the standard assembly.
type apiDriver struct {
	StarterEcho.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterEcho.Config) (*StarterEcho.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// Health-check endpoint; replace or extend with real routes.
	svr.Echo().GET("/ping", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"message": "pong"})
	})
	return svr, nil
}
