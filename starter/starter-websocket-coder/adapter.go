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

// adapter.go maps coder/websocket onto the framework-neutral
// go-spring.org/cloud/websocket capability.

package StarterWebsocketCoder

import (
	"context"
	"net/http"

	"github.com/coder/websocket"
	capws "go-spring.org/cloud/websocket"
)

// upgrader adapts coder/websocket's free-function Accept into the capability's
// method shape.
type upgrader struct{ raw *websocket.AcceptOptions }

// newUpgrader binds the accept options into the neutral capability.
func newUpgrader(raw *websocket.AcceptOptions) capws.Upgrader {
	return &upgrader{raw: raw}
}

func (u *upgrader) Upgrade(w http.ResponseWriter, r *http.Request) (capws.Conn, error) {
	c, err := websocket.Accept(w, r, u.raw)
	if err != nil {
		return nil, err
	}
	return &conn{c: c}, nil
}

// conn adapts *coderws.Conn to [capws.Conn]. coder's Read/Write take ctx
// directly, so cancellation and deadlines propagate without translation.
type conn struct{ c *websocket.Conn }

func (c *conn) Read(ctx context.Context) (capws.MessageType, []byte, error) {
	typ, payload, err := c.c.Read(ctx)
	if err != nil {
		return 0, nil, err
	}
	mt := capws.Binary
	if typ == websocket.MessageText {
		mt = capws.Text
	}
	return mt, payload, nil
}

func (c *conn) Write(ctx context.Context, typ capws.MessageType, payload []byte) error {
	t := websocket.MessageBinary
	if typ == capws.Text {
		t = websocket.MessageText
	}
	return c.c.Write(ctx, t, payload)
}

func (c *conn) Close() error { return c.c.CloseNow() }

func (c *conn) Subprotocol() string { return c.c.Subprotocol() }
