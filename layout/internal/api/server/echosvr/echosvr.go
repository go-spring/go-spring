// Package echosvr wires a echo server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it provides the RegisterFunc bean that
// mounts this service's routes on the "api" instance under ${spring.echo.api}
// (see conf/app.properties); starter-echo owns the native server and drives
// startup and graceful shutdown. Add routes and middleware in the RegisterFunc
// as your service grows.

package echosvr

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
)

func init() {
	// The starter registers one server bean per ${spring.echo.<name>} entry and
	// mounts nothing: this package provides the RegisterFunc that mounts this
	// service's routes on the "api" instance.
	gs.Provide(func() StarterEcho.RegisterFunc {
		return func(_ string, s *StarterEcho.Server) error {
			// Health-check endpoint; replace or extend with real routes.
			s.Echo().GET("/ping", func(c echo.Context) error {
				return c.JSON(http.StatusOK, map[string]string{"message": "pong"})
			})
			return nil
		}
	}).Caller(1)
}
