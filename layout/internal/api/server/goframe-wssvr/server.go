// Package goframe_wssvr wires a goframe WebSocket server into the Go-Spring
// lifecycle. It provides the RegisterFunc bean that binds the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package goframe_wssvr

import (
	"go-spring.org/spring/gs"
	StarterGoFrameWS "go-spring.org/starter-goframe/ws"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the RegisterFunc that binds
	// this service on the "api" instance. It is a bean, so it injects this
	// service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEWebsocketController) StarterGoFrameWS.RegisterFunc {
		return func(_ string, s *StarterGoFrameWS.Server) error {
			// Routes go on the raw server because an upgrade route must not sit
			// under goframe's response-wrapping middleware.
			s.WS().BindHandler("/ws/echo", ctrl.Echo)
			return nil
		}
	}).Caller(1)
	gs.Provide(&GS_PROJECT_NAMEWebsocketController{})
}
