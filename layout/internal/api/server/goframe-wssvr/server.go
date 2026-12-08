// Package goframe_wssvr wires goframe's WebSocket support into the Go-Spring
// lifecycle. goframe has no standalone WebSocket server: an HTTP route
// upgrades the connection through r.WebSocket() on a *ghttp.Server. This
// package exports the gs.Server built by starter-goframe/ws (a plain library
// that registers nothing) and binds the upgrade routes on it, so the endpoints
// listen on their own port (address under ${spring.goframe.ws.server}, see
// conf/app.properties), separate from every other server. There is no
// request-response IDL surface — the wire codec agreed with the client lives
// in idl/goframe-ws/payload.proto and the dispatch loop lives in the
// controller in this package.
package goframe_wssvr

import (
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameWS "go-spring.org/starter-goframe/ws"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that mounts this service's WebSocket routes
	// on the server it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.goframe.ws.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.ws.server.addr"))

	gs.Provide(&GS_PROJECT_NAMEWebsocketController{})
}

// NewServer builds the goframe WebSocket server from ${spring.goframe.ws.server}
// and binds the upgrade routes on it.
func NewServer(cfg StarterGoFrameWS.Config, ctrl *GS_PROJECT_NAMEWebsocketController) (*StarterGoFrameWS.Server, error) {
	return StarterGoFrameWS.NewServer(cfg, func(s *ghttp.Server) {
		// Register all WebSocket endpoints here. Routes go on the raw server
		// because an upgrade route must not sit under goframe's
		// response-wrapping middleware.
		s.BindHandler("/ws/echo", ctrl.Echo)
	})
}
