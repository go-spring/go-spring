// Package ginsvr wires a gin server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it provides the Driver bean that
// assembles the "api" instance under ${spring.gin.api} (see conf/app.properties)
// and mounts a health-check route on the engine; starter-gin owns the native server and drives
// startup and graceful shutdown. Add routes and middleware in the Driver as
// your service grows.

package ginsvr

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
)

func init() {
	// The starter registers one server bean per ${spring.gin.<name>} entry and
	// mounts nothing: this package provides the Driver that assembles the
	// "api" instance and registers this service's routes on its engine.
	gs.Provide(func() StarterGin.Driver { return apiDriver{} }).Name("ginApiDriver").Caller(1)
}

// apiDriver adds this service's routes to the standard assembly.
type apiDriver struct {
	StarterGin.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterGin.Config) (*StarterGin.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// Health-check endpoint; replace or extend with real routes.
	svr.Engine().GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "pong"})
	})
	return svr, nil
}
