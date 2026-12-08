// Package goframe_wssvr wires goframe WebSocket handlers into a single
// controller. Each handler is a ghttp handler that upgrades the request with
// r.WebSocket() and then owns the per-connection frame loop.
package goframe_wssvr

import (
	"github.com/gogf/gf/v2/net/ghttp"
)

// GS_PROJECT_NAMEWebsocketController owns the per-connection dispatch loop for
// the goframe WebSocket server. There is no controller matrix in
// api/controller — the frame codec and dispatch are self-contained here.
type GS_PROJECT_NAMEWebsocketController struct{}

// Echo upgrades the request to a WebSocket connection, reads each message and
// writes it back unchanged until the peer closes the connection or an error
// occurs. Replace this loop with real dispatch: decode the pb.Frame, dispatch
// on Frame.Type, and write the encoded response back.
func (c *GS_PROJECT_NAMEWebsocketController) Echo(r *ghttp.Request) {
	ws, err := r.WebSocket()
	if err != nil {
		// Handshake failed (bad headers, wrong method, etc); ghttp has already
		// written the error response.
		return
	}
	defer ws.Close()
	for {
		mt, msg, err := ws.ReadMessage()
		if err != nil {
			return
		}
		if err = ws.WriteMessage(mt, msg); err != nil {
			return
		}
	}
}
