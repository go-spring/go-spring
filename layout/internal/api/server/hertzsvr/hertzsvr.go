// Package hertzsvr wires a hertz server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it provides the Server bean that builds
// the "api" instance under ${spring.hertz.api} (see conf/app.properties) on the
// starter's standard assembly and mounts this service's routes; starter-hertz
// owns the native server and drives startup and graceful shutdown. Add routes
// and middleware in the Server bean as your service grows.

package hertzsvr

import (
	"context"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterHertz "go-spring.org/starter-hertz"
)

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then this service's routes on the engine.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterHertz.Config, runtime *inbound.Runtime) (*StarterHertz.Instance, error) {
	s, err := StarterHertz.NewInstance(config)
	if err != nil {
		return nil, err
	}
	// Health-check endpoint; replace or extend with real routes.
	s.Hertz.GET("/ping", func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, map[string]string{"message": "pong"})
	})
	return s, nil
}

func init() {
	// The starter registers one server bean per ${spring.hertz.<name>} entry,
	// built by the Server bean named after the entry: this one.
	gs.Provide(func() StarterHertz.Server { return apiServer{} }).Name("api")
}
