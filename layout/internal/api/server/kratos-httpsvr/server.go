// Package kratos_httpsvr wires a kratos HTTP server into the Go-Spring
// lifecycle. It provides the RegisterFunc bean that registers the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package kratos_httpsvr

import (
	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"

	"GS_PROJECT_MODULE/idl/kratos-http/pb"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the RegisterFunc that
	// registers this service on the "api" instance. It is a bean, so it injects
	// this service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterKratosHTTP.RegisterFunc {
		return func(_ string, s *StarterKratosHTTP.Server) error {
			pb.RegisterGS_PROJECT_NAMEServer(s.HTTP(), ctrl)
			return nil
		}
	}).Caller(1)
}
