// Package goframe_grpcsvr wires the goframe gRPC (grpcx) server into the
// Go-Spring lifecycle. It exports the gs.Server built by
// starter-goframe/grpc (a plain library that registers nothing) and registers
// the composed controller on it as the generated service. The starter owns
// the grpcx server (address under ${spring.goframe.grpc.server}, see
// conf/app.properties) and drives startup and graceful shutdown.
package goframe_grpcsvr

import (
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"google.golang.org/grpc"

	"GS_PROJECT_MODULE/idl/goframe-grpc/pb"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that binds this service's controller to the
	// server it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.grpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.grpc.server.addr"))
}

// NewServer builds the goframe gRPC server from ${spring.goframe.grpc.server}
// and registers services on it.
func NewServer(cfg StarterGoFrameGRPC.Config, ctrl *GS_PROJECT_NAMEController) (*StarterGoFrameGRPC.Server, error) {
	return StarterGoFrameGRPC.NewServer(cfg, func(s grpc.ServiceRegistrar) {
		pb.RegisterGS_PROJECT_NAMEServer(s, ctrl)
	})
}
