// Package ginsvr wires a gin server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it provides the Driver bean that builds
// the "api" instance under ${spring.gin.api} (see conf/app.properties) on the
// starter's standard assembly and mounts this service's routes; starter-gin
// owns the native server and drives startup and graceful shutdown. Add routes
// and middleware in the Driver as your service grows.

package ginsvr

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
)

// apiDriver is this service's Driver: the standard assembly the starter's
// bundled DefaultDriver builds, then this service's routes on the engine.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGin.Config) (*StarterGin.Server, error) {
	s, err := StarterGin.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// Health-check endpoint; replace or extend with real routes.
	s.Engine().GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "pong"})
	})
	return s, nil
}

func init() {
	// The starter registers one server bean per ${spring.gin.<name>} entry,
	// built by the Driver bean the entry's ${driver} key names: this one.
	gs.Provide(func() StarterGin.Driver { return apiDriver{} }).Name("api")
}
