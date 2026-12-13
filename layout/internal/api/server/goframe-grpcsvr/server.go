// Package goframe_grpcsvr wires a goframe gRPC server into the Go-Spring
// lifecycle. It provides the RegisterFunc bean that registers the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package goframe_grpcsvr

import (
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"

	"GS_PROJECT_MODULE/idl/goframe-grpc/pb"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the RegisterFunc that
	// registers this service on the "api" instance. It is a bean, so it injects
	// this service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGoFrameGRPC.RegisterFunc {
		return func(_ string, s *StarterGoFrameGRPC.Server) error {
			pb.RegisterGS_PROJECT_NAMEServer(s.GRPC(), ctrl)
			return nil
		}
	}).Caller(1)
}
