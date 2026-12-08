// Package dubbosvr wires a Dubbo (triple) server into the Go-Spring lifecycle.
// It exports the gs.Server built by starter-dubbo (a plain library that
// registers nothing) and registers the composed controller on it as the
// generated service handler. starter-dubbo owns the dubbo-go instance and
// server (address under ${spring.dubbo.server}, see conf/app.properties) and
// drives startup and graceful shutdown. Add registry or tracing options
// through the options passed to StarterDubbo.NewServer as the service grows.
package dubbosvr

import (
	dubbo "dubbo.apache.org/dubbo-go/v3/server"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"

	"GS_PROJECT_MODULE/idl/dubbo/triple"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that binds this service's controller to the
	// server it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.dubbo.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.dubbo.server.addr"))
}

// NewServer builds the Dubbo (triple) server from ${spring.dubbo.server} and
// registers services on it.
func NewServer(cfg StarterDubbo.Config, ctrl *GS_PROJECT_NAMEController) (*StarterDubbo.Server, error) {
	return StarterDubbo.NewServer(cfg, func(svr *dubbo.Server) error {
		return triple.RegisterGS_PROJECT_NAMEServiceHandler(svr, ctrl)
	})
}
