// Package hertzsvr wires a hertz server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it provides the Driver bean that
// assembles the "api" instance under ${spring.hertz.api} (see conf/app.properties)
// and mounts a health-check route on the engine; starter-hertz owns the native server and drives
// startup and graceful shutdown. Add routes and middleware in the Driver as
// your service grows.

package hertzsvr

import (
	"context"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	"go-spring.org/spring/gs"
	StarterHertz "go-spring.org/starter-hertz"
)

func init() {
	// The starter registers one server bean per ${spring.hertz.<name>} entry and
	// mounts nothing: this package provides the Driver that assembles the
	// "api" instance and registers this service's routes on its engine.
	gs.Provide(func() StarterHertz.Driver { return apiDriver{} }).Name("hertzApiDriver").Caller(1)
}

// apiDriver adds this service's routes to the standard assembly.
type apiDriver struct {
	StarterHertz.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterHertz.Config) (*StarterHertz.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// Health-check endpoint; replace or extend with real routes.
	svr.Hertz().GET("/ping", func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, map[string]string{"message": "pong"})
	})
	return svr, nil
}
