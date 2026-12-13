// Package kratos_grpcsvr wires a kratos gRPC server into the Go-Spring
// lifecycle. It provides the RegisterFunc bean that registers the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package kratos_grpcsvr

import (
	"go-spring.org/spring/gs"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"

	"GS_PROJECT_MODULE/idl/kratos-grpc/pb"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the RegisterFunc that
	// registers this service on the "api" instance. It is a bean, so it injects
	// this service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterKratosGRPC.RegisterFunc {
		return func(_ string, s *StarterKratosGRPC.Server) error {
			pb.RegisterGS_PROJECT_NAMEServer(s.GRPC(), ctrl)
			return nil
		}
	}).Caller(1)
}
