// Package hertzsvr wires a hertz server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it provides the RegisterFunc bean that
// mounts this service's routes on the "api" instance under ${spring.hertz.api}
// (see conf/app.properties); starter-hertz owns the native server and drives
// startup and graceful shutdown. Add routes and middleware in the RegisterFunc
// as your service grows.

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
	// mounts nothing: this package provides the RegisterFunc that mounts this
	// service's routes on the "api" instance.
	gs.Provide(func() StarterHertz.RegisterFunc {
		return func(_ string, s *StarterHertz.Server) error {
			// Health-check endpoint; replace or extend with real routes.
			s.Hertz().GET("/ping", func(_ context.Context, c *app.RequestContext) {
				c.JSON(http.StatusOK, map[string]string{"message": "pong"})
			})
			return nil
		}
	}).Caller(1)
}
