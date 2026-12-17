// Package grpcsvr wires a gRPC server into the Go-Spring lifecycle. It
// provides the Driver bean that builds the "api" instance under
// ${spring.grpc.api} (see conf/app.properties) on the starter's standard
// assembly and registers the composed controller on it;
// starter-grpc-server owns the *grpc.Server and drives startup and graceful
// shutdown.
package grpcsvr

import (
	"context"
	"go-spring.org/spring/gs"
	StarterGRPCServer "go-spring.org/starter-grpc-server"

	"GS_PROJECT_MODULE/idl/grpc/pb"
)

func init() {
	// The starter registers one server bean per ${spring.grpc.<name>} entry and
	// no service: this package provides the Driver that registers this service
	// on the "api" instance. It is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGRPCServer.Driver {
		return &apiDriver{ctrl: ctrl}
	}).Name("api")
}

// apiDriver is this service's Driver: the standard assembly the starter's
// bundled DefaultDriver builds, then this service's controller registered on
// it. Interceptors and other grpc.ServerOptions go here too — call
// Config.ServerOptions, append yours, build the *grpc.Server and wrap it with
// StarterGRPCServer.NewServer.
type apiDriver struct {
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
	s, err := StarterGRPCServer.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	pb.RegisterGS_PROJECT_NAMEServer(s.GRPC(), d.ctrl)
	return s, nil
}
