// Package kitex_grpcsvr wires the Kitex gRPC/protobuf server into the
// Go-Spring lifecycle. It provides the Server bean of ${spring.kitex}, which
// starter-kitex builds the server through and drives startup and graceful
// shutdown.
package kitex_grpcsvr

import (
	kitexservice "GS_PROJECT_MODULE/idl/kitex-grpc/kitex_gen/svc/gs_project_nameservice"
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
)

func init() {
	// The starter builds its server from a Server bean: this package provides
	// it, named "kitex", and it injects this service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterKitex.Server {
		return &apiServer{ctrl: ctrl}
	}).Name("kitex")
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then this service's controller registered on it.
type apiServer struct {
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, runtime *inbound.Runtime) (*StarterKitex.Instance, error) {
	s, err := StarterKitex.NewInstance(config)
	if err != nil {
		return nil, err
	}
	if err := kitexservice.RegisterService(s.Server, d.ctrl); err != nil {
		return nil, err
	}
	return s, nil
}
