// Package ginsvr wires a Gin HTTP server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it exports the gs.Server built by
// starter-gin (a plain library that registers nothing) and mounts a
// health-check route. starter-gin owns the *gin.Engine and its HTTP server
// (address under ${spring.gin.server}, see conf/app.properties) and drives
// startup and graceful shutdown. Add routes, middleware, and groups in routes
// as your service grows.
package ginsvr

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that mounts this service's routes on the
	// engine it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.gin.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.gin.server.addr"))
}

// NewServer builds the gin server from ${spring.gin.server} and mounts routes.
func NewServer(cfg StarterGin.Config) (*StarterGin.Server, error) {
	return StarterGin.NewServer(cfg, routes)
}

// routes owns the whole engine: application middleware first, then routes.
func routes(e *gin.Engine) {
	// Health-check endpoint; replace or extend with real routes.
	e.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "pong"})
	})
}
