// Package kratos_wssvr wires kratos-WebSocket message handlers into a single
// controller. WebSocket is message-typed, not RPC-typed: a NetMessageType
// constant selects the handler and the payload type is agreed out of band.
package kratos_wssvr

import (
	"GS_PROJECT_MODULE/idl/kratos-ws/pb"

	kws "github.com/tx7do/kratos-transport/transport/websocket"
)

// EchoMessageType is the message type of the /ws echo endpoint. The client
// must send the same value in its frame header.
const EchoMessageType kws.NetMessageType = 1

// GS_PROJECT_NAMEWebsocketController owns the kratos-WebSocket message
// handlers. Unlike the RPC servers there is no protocol-agnostic business
// entrypoint per method here; each message type is bound to a handler that
// replies asynchronously over the same session.
type GS_PROJECT_NAMEWebsocketController struct{}

// Register binds every message type to its handler on the server.
func (c *GS_PROJECT_NAMEWebsocketController) Register(ws *kws.Server) error {
	kws.RegisterServerMessageHandler(ws, EchoMessageType, c.echo(ws))
	return nil
}

// echo sends the payload back with the same message type. Replace this with
// real dispatch: call an embedded controller method and send its reply with
// ws.SendMessage.
func (c *GS_PROJECT_NAMEWebsocketController) echo(ws *kws.Server) func(kws.SessionID, *pb.EchoPayload) error {
	return func(sessionID kws.SessionID, req *pb.EchoPayload) error {
		return ws.SendMessage(sessionID, EchoMessageType, req)
	}
}
