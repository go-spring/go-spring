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

// Command example is the go-zero/rest WebSocket example: one configured
// server, mounted through the application's Server bean, carrying a WebSocket route
// on the native rest.Server. WebSocket is the one non-request/response shape
// go-zero serves on top of rest.Server, and go-zero's .api DSL cannot describe
// it, so the route is hand-written: the handler upgrades the connection and
// owns it for its whole lifetime, answering one frame per frame. The app
// self-asserts with a real WebSocket client and exits non-zero on failure.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

func init() {
	gs.Provide(func() *Greeter { return &Greeter{prefix: "Hello"} })
	// The Server bean's constructor takes the handler bean, so the WebSocket
	// route answers through the injected Greeter.
	gs.Provide(func(g *Greeter) StarterGoZeroREST.Server { return &apiServer{g: g} }).Name("go-zero-rest")
}

// apiServer mounts the WebSocket route on a server built by NewInstance.
type apiServer struct {
	g *Greeter
}

func (d *apiServer) Build(_ context.Context, _ string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	instance, err := StarterGoZeroREST.NewInstance(config, nil)
	if err != nil {
		return nil, err
	}
	instance.REST.AddRoutes([]rest.Route{
		{Method: http.MethodGet, Path: "/greet", Handler: d.greetWS},
	})
	return instance, nil
}

// Greeter is the bean the Server bean injects.
type Greeter struct {
	prefix string
}

func (g *Greeter) greet(name string) string { return g.prefix + ", " + name + "!" }

// greetReq and greetResp are the JSON frames exchanged over the socket.
type greetReq struct {
	Name string `json:"name"`
}

type greetResp struct {
	Greeting string `json:"greeting"`
}

// upgrader turns an inbound HTTP request into a WebSocket connection. The
// zero-value CheckOrigin rejects cross-origin browser clients; this example
// allows all origins because the client is a local process, not a browser.
var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// greetWS upgrades the request and, for each JSON frame it receives, answers
// with one frame built by the injected Greeter. The handler owns the
// connection for its whole lifetime instead of returning after one
// request/response — that is what makes it a WebSocket route rather than a
// REST one; httpx.Parse / httpx.OkJsonCtx play no part once upgraded. The
// upgrade needs the response writer to support http.Hijacker, which go-zero's
// rest.Server wrapper does.
func (d *apiServer) greetWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		// Upgrade already wrote the HTTP error response; just log.
		logx.WithContext(r.Context()).Errorf("ws upgrade failed: %v", err)
		return
	}
	defer conn.Close()

	for {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			// A normal client-side Close is not an error worth logging.
			if websocket.IsUnexpectedCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				logx.WithContext(r.Context()).Errorf("ws read: %v", err)
			}
			return
		}
		if mt != websocket.TextMessage && mt != websocket.BinaryMessage {
			continue
		}
		var req greetReq
		if err := json.Unmarshal(data, &req); err != nil {
			_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"error":"bad json"}`))
			continue
		}
		resp, _ := json.Marshal(greetResp{Greeting: d.g.greet(req.Name)})
		if err := conn.WriteMessage(websocket.TextMessage, resp); err != nil {
			logx.WithContext(r.Context()).Errorf("ws write: %v", err)
			return
		}
	}
}

func main() {
	smoke.Run(runTest)
}

// runTest opens one socket, exchanges two frames over the same connection and
// closes it cleanly; fail exits non-zero.
//
// The parameter is what the self-test is given: the address the
// spring.go-zero-rest entry listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.go-zero-rest.addr}"`
}) {
	conn := dial(ts.Addr)

	// One malformed frame proves the per-frame error path does not tear the
	// connection down; the next frame still gets its answer.
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{not json`))
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, bad, _ := conn.ReadMessage()
	if string(bad) != `{"error":"bad json"}` {
		smoke.Fail("bad frame: got %q", bad)
	}
	fmt.Println("bad frame answered:", string(bad))

	for _, name := range []string{"go-zero", "WebSocket"} {
		req, _ := json.Marshal(greetReq{Name: name})
		if err := conn.WriteMessage(websocket.TextMessage, req); err != nil {
			smoke.Fail("write frame: %v", err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, data, err := conn.ReadMessage()
		if err != nil {
			smoke.Fail("read frame: %v", err)
		}
		var out greetResp
		if err := json.Unmarshal(data, &out); err != nil {
			smoke.Fail("decode frame %q: %v", data, err)
		}
		if want := (&Greeter{prefix: "Hello"}).greet(name); out.Greeting != want {
			smoke.Fail("greeting: got %q want %q", out.Greeting, want)
		}
		fmt.Println("frame answered:", string(data))
	}

	// A clean close makes the server's read loop return without an error log.
	_ = conn.WriteMessage(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
	_ = conn.Close()
}

// dial retries until the server is listening; rest.Server binds inside Start.
func dial(addr string) *websocket.Conn {
	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = 5 * time.Second
	var conn *websocket.Conn
	smoke.Retry(func() error {
		var err error
		conn, _, err = dialer.Dial("ws://"+addr+"/greet", nil)
		return err
	}, 5*time.Second, "dial ws://"+addr+"/greet")
	return conn
}
