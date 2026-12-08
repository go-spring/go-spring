// Package kratos_grpcsvr wires the kratos gRPC server into the Go-Spring
// lifecycle. It exports the gs.Server built by starter-kratos/grpc (a plain
// library that registers nothing) and registers the composed controller on it
// as the generated service. The starter owns the kratos transport server and
// the App around it (address under ${spring.kratos.grpc.server}, see
// conf/app.properties) and drives startup and graceful shutdown. Add kratos
// middleware or a registrar through the options passed to
// StarterKratosGRPC.NewServer as the service grows.
package kratos_grpcsvr

import (
	"github.com/go-kratos/kratos/v2/transport/grpc"
	"go-spring.org/spring/gs"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"

	"GS_PROJECT_MODULE/idl/kratos-grpc/pb"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that binds this service's controller to the
	// server it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.kratos.grpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.kratos.grpc.server.addr"))
}

// NewServer builds the kratos gRPC server from ${spring.kratos.grpc.server}
// and registers services on it.
func NewServer(cfg StarterKratosGRPC.Config, ctrl *GS_PROJECT_NAMEController) (*StarterKratosGRPC.Server, error) {
	return StarterKratosGRPC.NewServer(cfg, func(svr *grpc.Server) error {
		pb.RegisterGS_PROJECT_NAMEServer(svr, ctrl)
		return nil
	})
}
