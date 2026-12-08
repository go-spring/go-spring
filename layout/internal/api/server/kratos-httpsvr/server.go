// Package kratos_httpsvr wires the kratos HTTP server into the Go-Spring
// lifecycle. It exports the gs.Server built by starter-kratos/http (a plain
// library that registers nothing) and registers the composed controller on it
// as the generated service. The starter owns the kratos transport server and
// the App around it (address under ${spring.kratos.http.server}, see
// conf/app.properties) and drives startup and graceful shutdown. Add kratos
// middleware or a registrar through the options passed to
// StarterKratosHTTP.NewServer as the service grows.
package kratos_httpsvr

import (
	"github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"

	"GS_PROJECT_MODULE/idl/kratos-http/pb"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that binds this service's controller to the
	// server it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.kratos.http.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.kratos.http.server.addr"))
}

// NewServer builds the kratos HTTP server from ${spring.kratos.http.server}
// and registers routes on it.
func NewServer(cfg StarterKratosHTTP.Config, ctrl *GS_PROJECT_NAMEController) (*StarterKratosHTTP.Server, error) {
	return StarterKratosHTTP.NewServer(cfg, func(svr *http.Server) error {
		pb.RegisterGS_PROJECT_NAMEServer(svr, ctrl)
		return nil
	})
}
