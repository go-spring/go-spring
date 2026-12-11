// Package grpcsvr wires a gRPC server into the Go-Spring lifecycle. It
// provides the Driver bean that assembles the "api" instance under
// ${spring.grpc.api} (see conf/app.properties) and registers the composed
// controller on it as the generated service; starter-grpc-server owns the
// *grpc.Server and drives startup and graceful shutdown. Add interceptors by
// giving the driver options of its own (Config.ServerOptions) as the service
// grows.
package grpcsvr

import (
	"context"

	"go-spring.org/spring/gs"
	StarterGRPCServer "go-spring.org/starter-grpc-server"

	"GS_PROJECT_MODULE/idl/grpc/pb"
)

func init() {
	// The starter registers one server bean per ${spring.grpc.<name>} entry
	// and no service: this package provides the Driver that assembles the
	// "api" instance. The Driver is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGRPCServer.Driver {
		return grpcDriver{ctrl: ctrl}
	}).Name("grpcDriver").Caller(1)
}

// grpcDriver adds this service to the standard assembly.
type grpcDriver struct {
	StarterGRPCServer.DefaultDriver
	ctrl *GS_PROJECT_NAMEController
}

func (d grpcDriver) CreateServer(ctx context.Context, name string, c StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	pb.RegisterGS_PROJECT_NAMEServer(svr.GRPC(), d.ctrl)
	return svr, nil
}
