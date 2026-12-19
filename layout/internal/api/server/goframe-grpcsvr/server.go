// Package goframe_grpcsvr wires a goframe gRPC server into the Go-Spring
// lifecycle. It provides the Server bean that registers the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package goframe_grpcsvr

import (
	"GS_PROJECT_MODULE/idl/goframe-grpc/pb"
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Server bean that
	// registers this service on the "api" entry. It is a bean, so it injects
	// this service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGoFrameGRPC.Server {
		return &apiServer{ctrl: ctrl}
	}).Name("api")
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then this service registers on it.
type apiServer struct {
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterGoFrameGRPC.Config, runtime *inbound.Runtime) (*StarterGoFrameGRPC.Instance, error) {
	s, err := StarterGoFrameGRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	pb.RegisterGS_PROJECT_NAMEServer(s.GRPC, d.ctrl)
	return s, nil
}
