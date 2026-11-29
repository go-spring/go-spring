/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

// adapter.go maps gorilla/websocket onto the framework-neutral
// go-spring.org/cloud/websocket capability. It is deliberately thin: the only
// decisions here are message-type mapping and deadline propagation.

package StarterWebsocketGorilla

import (
	"context"
	"net/http"

	"github.com/gorilla/websocket"
	capws "go-spring.org/cloud/websocket"
)

// upgrader adapts *gorilla.Upgrader to [capws.Upgrader].
type upgrader struct{ raw *websocket.Upgrader }

// newUpgrader wraps a gorilla upgrader as the neutral capability.
func newUpgrader(raw *websocket.Upgrader) capws.Upgrader {
	return &upgrader{raw: raw}
}

func (u *upgrader) Upgrade(w http.ResponseWriter, r *http.Request) (capws.Conn, error) {
	c, err := u.raw.Upgrade(w, r, nil)
	if err != nil {
		return nil, err
	}
	return &conn{c: c}, nil
}

// conn adapts *gorilla.Conn to [capws.Conn]. gorilla takes no context, so a
// deadline on ctx becomes the connection's read/write deadline; cancellation
// without a deadline is observed by the next operation.
type conn struct{ c *websocket.Conn }

func (c *conn) Read(ctx context.Context) (capws.MessageType, []byte, error) {
	if d, ok := ctx.Deadline(); ok {
		_ = c.c.SetReadDeadline(d)
	}
	typ, payload, err := c.c.ReadMessage()
	if err != nil {
		return 0, nil, err
	}
	mt := capws.Binary
	if typ == websocket.TextMessage {
		mt = capws.Text
	}
	return mt, payload, nil
}

func (c *conn) Write(ctx context.Context, typ capws.MessageType, payload []byte) error {
	if d, ok := ctx.Deadline(); ok {
		_ = c.c.SetWriteDeadline(d)
	}
	t := websocket.BinaryMessage
	if typ == capws.Text {
		t = websocket.TextMessage
	}
	return c.c.WriteMessage(t, payload)
}

func (c *conn) Close() error { return c.c.Close() }

func (c *conn) Subprotocol() string { return c.c.Subprotocol() }
