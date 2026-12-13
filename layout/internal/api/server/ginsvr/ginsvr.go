// Package ginsvr wires a gin server into the Go-Spring lifecycle. It is
// intentionally IDL-free and minimal: it provides the RegisterFunc bean that
// mounts this service's routes on the "api" instance under ${spring.gin.api}
// (see conf/app.properties); starter-gin owns the native server and drives
// startup and graceful shutdown. Add routes and middleware in the RegisterFunc
// as your service grows.

package ginsvr

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
)

func init() {
	// The starter registers one server bean per ${spring.gin.<name>} entry and
	// mounts nothing: this package provides the RegisterFunc that mounts this
	// service's routes on the "api" instance.
	gs.Provide(func() StarterGin.RegisterFunc {
		return func(_ string, s *StarterGin.Server) error {
			// Health-check endpoint; replace or extend with real routes.
			s.Engine().GET("/ping", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{"message": "pong"})
			})
			return nil
		}
	}).Caller(1)
}
