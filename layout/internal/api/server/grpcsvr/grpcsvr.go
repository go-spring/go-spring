// Package grpcsvr wires a gRPC server into the Go-Spring lifecycle. It
// provides the Server bean that builds the "api" instance under
// ${spring.grpc.api} (see conf/app.properties) on the starter's standard
// assembly and registers the composed controller on it;
// starter-grpc/server owns the *grpc.Server and drives startup and graceful
// shutdown.
package grpcsvr

import (
	"GS_PROJECT_MODULE/idl/grpc/pb"
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterGRPCServer "go-spring.org/starter-grpc/server"
)

func init() {
	// The starter registers one server bean per ${spring.grpc.<name>} entry and
	// no service: this package provides the Server bean that registers this
	// service on the "api" entry. It is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGRPCServer.Server {
		return &apiServer{ctrl: ctrl}
	}).Name("api")
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then this service's controller registered on
// it. Interceptors and other grpc.ServerOptions go here too — call
// Config.ServerOptions, append yours, build the *grpc.Server and wrap it with
// StarterGRPCServer.NewServer.
type apiServer struct {
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterGRPCServer.Config, runtime *inbound.Runtime) (*StarterGRPCServer.Instance, error) {
	s, err := StarterGRPCServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	pb.RegisterGS_PROJECT_NAMEServer(s.GRPC, d.ctrl)
	return s, nil
}
