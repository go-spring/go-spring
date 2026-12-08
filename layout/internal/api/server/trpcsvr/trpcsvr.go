// Package trpcsvr wires a tRPC server into the Go-Spring lifecycle. It
// exports the gs.Server built by starter-trpc (a plain library that registers
// nothing) and registers the composed controller on it as the generated
// service. starter-trpc owns the trpc-go server and its settings (address
// under ${spring.trpc.server}, see conf/app.properties) and drives startup
// and graceful shutdown.
package trpcsvr

import (
	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"
	"trpc.group/trpc-go/trpc-go/server"

	"GS_PROJECT_MODULE/idl/trpc/pb"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that binds this service's controller to the
	// server it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.trpc.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.trpc.server.addr"))
}

// NewServer builds the tRPC server from ${spring.trpc.server} and registers
// services on it.
func NewServer(cfg StarterTRPC.Config, ctrl *GS_PROJECT_NAMEController) (*StarterTRPC.Server, error) {
	return StarterTRPC.NewServer(cfg, func(svr *server.Server) {
		pb.RegisterGS_PROJECT_NAMEService(svr, ctrl)
	})
}
