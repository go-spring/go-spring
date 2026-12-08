// Package echosvr wires an Echo HTTP server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it exports the gs.Server built by
// starter-echo (a plain library that registers nothing) and mounts a
// health-check route. starter-echo owns the *echo.Echo and its HTTP server
// (address under ${spring.echo.server}, see conf/app.properties) and drives
// startup and graceful shutdown. Add routes, middleware, and groups in routes
// as your service grows.
package echosvr

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that mounts this service's routes on the
	// engine it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.echo.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.echo.server.addr"))
}

// NewServer builds the echo server from ${spring.echo.server} and mounts routes.
func NewServer(cfg StarterEcho.Config) (*StarterEcho.Server, error) {
	return StarterEcho.NewServer(cfg, routes)
}

// routes owns the whole engine: application middleware first, then routes.
func routes(e *echo.Echo) {
	// Health-check endpoint; replace or extend with real routes.
	e.GET("/ping", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"message": "pong"})
	})
}
