// Package goframe_httpsvr wires the goframe HTTP server into the Go-Spring
// lifecycle. It exports the gs.Server built by starter-goframe/http (a plain
// library that registers nothing) and registers the composed controller on it
// as the generated service. The starter owns the *ghttp.Server and its
// response-wrapping router group (address under ${spring.goframe.http.server},
// see conf/app.properties) and drives startup and graceful shutdown.
package goframe_httpsvr

import (
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"

	"GS_PROJECT_MODULE/idl/goframe-http/pb"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that binds this service's controller to the
	// router group it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.http.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.http.server.addr"))
}

// NewServer builds the goframe HTTP server from ${spring.goframe.http.server}
// and registers routes on it.
func NewServer(cfg StarterGoFrameHTTP.Config, ctrl *GS_PROJECT_NAMEController) (*StarterGoFrameHTTP.Server, error) {
	return StarterGoFrameHTTP.NewServer(cfg, func(group *ghttp.RouterGroup) {
		pb.RegisterGS_PROJECT_NAMEServer(group, ctrl)
	})
}
