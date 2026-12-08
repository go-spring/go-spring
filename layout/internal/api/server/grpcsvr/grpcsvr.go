// Package grpcsvr wires a gRPC server into the Go-Spring lifecycle. It
// exports the gs.Server built by starter-grpc-server (a plain library that
// registers nothing) and registers the composed controller on it as the
// generated service. starter-grpc-server owns the *grpc.Server and its
// transport settings (address under ${spring.grpc.server}, see
// conf/app.properties) and drives startup and graceful shutdown. Add
// interceptors through the options passed to StarterGRPCServer.NewServer as
// the service grows.
package grpcsvr

import (
	"go-spring.org/spring/gs"
	StarterGRPCServer "go-spring.org/starter-grpc-server"
	"google.golang.org/grpc"

	"GS_PROJECT_MODULE/idl/grpc/pb"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that binds this service's controller to the
	// server it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.grpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.grpc.server.addr"))
}

// NewServer builds the gRPC server from ${spring.grpc.server} and registers
// services on it.
func NewServer(cfg StarterGRPCServer.Config, ctrl *GS_PROJECT_NAMEController) (*StarterGRPCServer.Server, error) {
	return StarterGRPCServer.NewServer(cfg, func(svr *grpc.Server) {
		pb.RegisterGS_PROJECT_NAMEServer(svr, ctrl)
	})
}
