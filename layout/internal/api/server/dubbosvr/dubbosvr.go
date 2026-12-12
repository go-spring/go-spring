// Package dubbosvr wires a Dubbo (triple) server into the Go-Spring lifecycle.
// It provides the RegisterFunc bean that registers the composed controller on
// the server configured under spring.dubbo.server.<name> (see
// conf/app.properties); starter-dubbo owns the process-level dubbo-go instance
// and drives startup and graceful shutdown. Registries and other native
// capabilities come from the native dubbogo.yaml the global block points at.
package dubbosvr

import (
	"dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"

	"GS_PROJECT_MODULE/idl/dubbo/triple"
)

func init() {
	// The starter registers no service: this RegisterFunc registers the
	// composed controller. It is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterDubbo.RegisterFunc {
		return func(_ string, s *server.Server) error {
			return triple.RegisterGS_PROJECT_NAMEServiceHandler(s, ctrl)
		}
	}).Caller(1)
}
