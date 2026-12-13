// Package grpcsvr wires a gRPC server into the Go-Spring lifecycle. It
// provides the RegisterFunc bean that registers the composed controller on the
// "api" instance under ${spring.grpc.api} (see conf/app.properties);
// starter-grpc-server owns the *grpc.Server and drives startup and graceful
// shutdown.
package grpcsvr

import (
	"go-spring.org/spring/gs"
	StarterGRPCServer "go-spring.org/starter-grpc-server"

	"GS_PROJECT_MODULE/idl/grpc/pb"
)

func init() {
	// The starter registers one server bean per ${spring.grpc.<name>} entry and
	// no service: this package provides the RegisterFunc that registers this
	// service on the "api" instance. It is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGRPCServer.RegisterFunc {
		return func(_ string, s *StarterGRPCServer.Server) error {
			pb.RegisterGS_PROJECT_NAMEServer(s.GRPC(), ctrl)
			return nil
		}
	}).Caller(1)
}
