// Package goframe-grpcsvr wires a goframe gRPC server into the Go-Spring lifecycle. It
// provides the Driver bean that assembles the "api" instance and registers the
// composed controller on it; the framework starter owns the native server and
// drives startup and graceful shutdown.

package goframe_grpcsvr

import (
	"context"
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"

	"GS_PROJECT_MODULE/idl/goframe-grpc/pb"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Driver that assembles
	// the "api" instance. The Driver is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGoFrameGRPC.Driver {
		return goframeGrpcDriver{ctrl: ctrl}
	}).Name("goframeGrpcDriver").Caller(1)
}

// goframeGrpcDriver adds this service to the standard assembly.
type goframeGrpcDriver struct {
	StarterGoFrameGRPC.DefaultDriver
	ctrl *GS_PROJECT_NAMEController
}

func (d goframeGrpcDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	pb.RegisterGS_PROJECT_NAMEServer(svr.GRPC(), d.ctrl)
	return svr, nil
}
