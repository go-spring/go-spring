// Package ginsvr wires a gin server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it provides the Server bean that builds
// the "api" instance under ${spring.gin.api} (see conf/app.properties) on the
// starter's standard assembly and mounts this service's routes; starter-gin
// owns the native server and drives startup and graceful shutdown. Add routes
// and middleware in the Server bean as your service grows.

package ginsvr

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
)

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then this service's routes on the engine.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGin.Config, runtime *inbound.Runtime) (*StarterGin.Instance, error) {
	s, err := StarterGin.NewInstance(config)
	if err != nil {
		return nil, err
	}
	// Health-check endpoint; replace or extend with real routes.
	s.Engine.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "pong"})
	})
	return s, nil
}

func init() {
	// The starter registers one server bean per ${spring.gin.<name>} entry,
	// built by the Server bean named after the entry: this one.
	gs.Provide(func() StarterGin.Server { return apiServer{} }).Name("api")
}
