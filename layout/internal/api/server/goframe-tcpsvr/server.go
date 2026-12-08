// Package goframe_tcpsvr wires a raw-TCP server built on goframe's gtcp into
// the Go-Spring lifecycle. It exports the gs.Server built by
// starter-goframe/tcp (a plain library that registers nothing) and binds the
// connection controller as the server's handler. The starter owns the
// *gtcp.Server and its accept loop (address under ${spring.goframe.tcp.server},
// see conf/app.properties) and drives startup and graceful shutdown. There is
// no request-response IDL surface, only a frame codec agreed with the client
// (see idl/goframe-tcp/payload.proto); the per-connection loop lives in the
// controller in this package, so there is no controller matrix in
// api/controller.
package goframe_tcpsvr

import (
	"github.com/gogf/gf/v2/net/gtcp"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterGoFrameTCP "go-spring.org/starter-goframe/tcp"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that installs this service's connection
	// controller on the server it creates. Unlike the IDL servers there is no
	// handler interface to export: the controller bean is injected by its own
	// type.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.tcp.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.tcp.server.addr"))
}

// NewServer builds the goframe TCP server from ${spring.goframe.tcp.server}
// and installs the per-connection handler on it.
func NewServer(cfg StarterGoFrameTCP.Config, ctrl *GS_PROJECT_NAMETCPController) (*StarterGoFrameTCP.Server, error) {
	return StarterGoFrameTCP.NewServer(cfg, func(s *gtcp.Server) {
		// gtcp hands the handler a bare connection, outside any request
		// context, so the controller loop starts its own root context.
		s.SetHandler(func(conn *gtcp.Conn) {
			ctrl.Serve(log.RootFields(log.String("addr", cfg.Addr)), conn.Conn)
		})
	})
}
