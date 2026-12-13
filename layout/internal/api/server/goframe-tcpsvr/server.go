// Package goframe_tcpsvr wires a goframe TCP server into the Go-Spring
// lifecycle. It provides the RegisterFunc bean that binds the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package goframe_tcpsvr

import (
	"github.com/gogf/gf/v2/net/gtcp"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterGoFrameTCP "go-spring.org/starter-goframe/tcp"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the RegisterFunc that binds
	// this service on the "api" instance. It is a bean, so it injects this
	// service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMETCPController) StarterGoFrameTCP.RegisterFunc {
		return func(_ string, s *StarterGoFrameTCP.Server) error {
			// gtcp hands the handler a bare connection, outside any request
			// context, so the controller loop starts its own root context.
			s.TCP().SetHandler(func(conn *gtcp.Conn) {
				ctrl.Serve(log.RootFields(), conn.Conn)
			})
			return nil
		}
	}).Caller(1)
}
