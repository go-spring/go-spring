// Package kratos_wssvr wires a kratos WebSocket server into the Go-Spring
// lifecycle. It provides the RegisterFunc bean that registers the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package kratos_wssvr

import (
	"go-spring.org/spring/gs"
	StarterKratosWS "go-spring.org/starter-kratos/ws"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the RegisterFunc that
	// registers this service on the "api" instance. It is a bean, so it injects
	// this service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEWebsocketController) StarterKratosWS.RegisterFunc {
		return func(_ string, s *StarterKratosWS.Server) error {
			return ctrl.Register(s.WS())
		}
	}).Caller(1)
	gs.Provide(&GS_PROJECT_NAMEWebsocketController{})
}
