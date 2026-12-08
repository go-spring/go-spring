// Package kratos_wssvr wires the kratos-transport WebSocket server into the
// Go-Spring lifecycle. kratos has no first-party WebSocket transport; this
// package exports the gs.Server built by starter-kratos/ws (a plain library
// that registers nothing) and binds the message handlers on it. The endpoints
// listen on their own port (address under ${spring.kratos.ws.server}, see
// conf/app.properties), separate from every other server. There is no
// request-response IDL surface — the payload types live in idl/kratos-ws/pb
// and the handlers live in the controller in this package.
package kratos_wssvr

import (
	"go-spring.org/spring/gs"
	StarterKratosWS "go-spring.org/starter-kratos/ws"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that binds this service's message handlers
	// on the server it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.kratos.ws.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.kratos.ws.server.addr"))

	gs.Provide(&GS_PROJECT_NAMEWebsocketController{})
}

// NewServer builds the kratos WebSocket server from ${spring.kratos.ws.server}
// and registers message handlers on it.
func NewServer(cfg StarterKratosWS.Config, ctrl *GS_PROJECT_NAMEWebsocketController) (*StarterKratosWS.Server, error) {
	return StarterKratosWS.NewServer(cfg, ctrl.Register)
}
