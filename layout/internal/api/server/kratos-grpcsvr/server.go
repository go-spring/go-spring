// Package kratos-grpcsvr wires a kratos gRPC server into the Go-Spring lifecycle. It
// provides the Driver bean that assembles the "api" instance and registers the
// composed controller on it; the framework starter owns the native server and
// drives startup and graceful shutdown.

package kratos_grpcsvr

import (
	"context"
	"go-spring.org/spring/gs"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"

	"GS_PROJECT_MODULE/idl/kratos-grpc/pb"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Driver that assembles
	// the "api" instance. The Driver is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterKratosGRPC.Driver {
		return kratosGrpcDriver{ctrl: ctrl}
	}).Name("kratosGrpcDriver").Caller(1)
}

// kratosGrpcDriver adds this service to the standard assembly.
type kratosGrpcDriver struct {
	StarterKratosGRPC.DefaultDriver
	ctrl *GS_PROJECT_NAMEController
}

func (d kratosGrpcDriver) CreateServer(ctx context.Context, name string, c StarterKratosGRPC.Config) (*StarterKratosGRPC.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	pb.RegisterGS_PROJECT_NAMEServer(svr.GRPC(), d.ctrl)
	return svr, nil
}
