// Package hertzsvr wires a Hertz HTTP server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it exports the gs.Server built by
// starter-hertz (a plain library that registers nothing) and mounts a
// health-check route. starter-hertz owns the *server.Hertz and its listener
// (address under ${spring.hertz.server}, see conf/app.properties) and drives
// startup and graceful shutdown. Add routes and middleware in routes as your
// service grows.
package hertzsvr

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"net/http"

	"go-spring.org/spring/gs"
	StarterHertz "go-spring.org/starter-hertz"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that mounts this service's routes on the
	// engine it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.hertz.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.hertz.server.addr"))
}

// NewServer builds the hertz server from ${spring.hertz.server} and mounts routes.
func NewServer(cfg StarterHertz.Config) (*StarterHertz.Server, error) {
	return StarterHertz.NewServer(cfg, routes)
}

// routes owns the whole engine: application middleware first, then routes.
func routes(h *server.Hertz) {
	// Health-check endpoint; replace or extend with real routes.
	h.GET("/ping", func(_ context.Context, c *app.RequestContext) {
		c.JSON(http.StatusOK, map[string]string{"message": "pong"})
	})
}
