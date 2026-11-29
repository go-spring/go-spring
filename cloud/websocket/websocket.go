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

// Package websocket defines a framework-neutral WebSocket upgrade capability:
// one [Upgrader] promotes an *http.Request into a [Conn], and business code
// reads and writes messages without depending on gorilla/websocket or
// coder/websocket.
//
// A starter binds its library to this seam and reports the result as an
// [Upgrader] bean. The capability owns no listener and no HTTP server: the
// upgrader is mounted on whatever server the application already runs.
//
// Context semantics: Read and Write honour a deadline on ctx where the
// underlying connection supports deadlines. Cancellation without a deadline is
// observed by the next operation, not in the middle of a blocking read.
package websocket

import (
	"context"
	"net/http"
)

// MessageType is the kind of a WebSocket message.
type MessageType int

const (
	// Text is a UTF-8 text message.
	Text MessageType = iota + 1
	// Binary is an opaque binary message.
	Binary
)

// Conn is one upgraded WebSocket connection. Implementations must be safe for
// one concurrent reader and one concurrent writer (the WebSocket framing
// guarantee); Close is safe to call concurrently.
type Conn interface {
	// Read returns the next message. It blocks until a message arrives, the
	// connection fails, or ctx's deadline/cancellation is observed.
	Read(ctx context.Context) (MessageType, []byte, error)

	// Write sends one message, preserving typ.
	Write(ctx context.Context, typ MessageType, payload []byte) error

	// Close closes the connection immediately.
	Close() error

	// Subprotocol returns the subprotocol negotiated during the handshake, or
	// the empty string when none was selected.
	Subprotocol() string
}

// Upgrader promotes an HTTP request into a WebSocket connection. It is the
// capability bean a starter registers; the concrete library (and its tuning
// knobs) stays behind the driver's config.
type Upgrader interface {
	// Upgrade performs the handshake and takes over the connection. It must be
	// called before writing anything else to w; on error the HTTP response has
	// already been written where the library can do so.
	Upgrade(w http.ResponseWriter, r *http.Request) (Conn, error)
}
