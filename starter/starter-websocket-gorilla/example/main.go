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

package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
	capws "go-spring.org/cloud/websocket"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-websocket-gorilla"
)

func init() {
	gs.Provide(&Controller{})

	// The websocket starter no longer owns an HTTP server: it only contributes
	// a configured *websocket.Upgrader. We mount the WebSocket routes onto the
	// HTTP server that Go-Spring already runs by providing a custom
	// *gs.HttpServeMux (which overrides the default http.DefaultServeMux).
	gs.Provide(func(c *Controller, upgrader capws.Upgrader) *gs.HttpServeMux {
		mux := http.NewServeMux()

		// Route 1: plain text echo, guarded by the X-App middleware.
		mux.Handle("/echo", requireApp(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := upgrader.Upgrade(w, r)
			if err != nil {
				log.Error(r.Context(), log.TagAppDef, err, "Failed to upgrade /echo")
				return
			}
			c.Echo(r.Context(), conn)
		})))

		// Route 2: JSON message echo, also guarded by the X-App middleware.
		mux.Handle("/json", requireApp(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := upgrader.Upgrade(w, r)
			if err != nil {
				log.Error(r.Context(), log.TagAppDef, err, "Failed to upgrade /json")
				return
			}
			c.EchoJSON(r.Context(), conn)
		})))

		// Route 3: guarded route used to demonstrate that the middleware
		// rejects requests missing the X-App header before any upgrade.
		mux.Handle("/guard", requireApp(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := upgrader.Upgrade(w, r)
			if err != nil {
				log.Error(r.Context(), log.TagAppDef, err, "Failed to upgrade /guard")
				return
			}
			c.Echo(r.Context(), conn)
		})))

		return &gs.HttpServeMux{Handler: mux}
	})
}

// requireApp is an HTTP middleware that only lets requests carrying the
// header `X-App: go-spring` reach the upgrade handler. Everything else
// gets a 403 before the WebSocket handshake even starts.
func requireApp(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-App") != "go-spring" {
			http.Error(w, "forbidden: missing or invalid X-App header", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type Controller struct{}

// Echo reads each message from the connection and writes it back unchanged
// until the peer closes the connection or an error occurs.
func (c *Controller) Echo(ctx context.Context, conn capws.Conn) {
	defer conn.Close()
	for {
		mt, msg, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if err = conn.Write(ctx, mt, msg); err != nil {
			return
		}
	}
}

// EchoRequest is the payload the /json route accepts.
type EchoRequest struct {
	Name string `json:"name"`
}

// EchoResponse is the payload the /json route emits.
type EchoResponse struct {
	Message string `json:"message"`
}

// EchoJSON reads a JSON EchoRequest from the connection and writes back a
// JSON EchoResponse greeting the requested name.
func (c *Controller) EchoJSON(ctx context.Context, conn capws.Conn) {
	defer conn.Close()
	for {
		_, payload, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var req EchoRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return
		}
		resp := EchoResponse{Message: "Hi, " + req.Name}
		out, err := json.Marshal(resp)
		if err != nil {
			return
		}
		if err := conn.Write(ctx, capws.Text, out); err != nil {
			return
		}
	}
}

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

func main() {
	flag.Parse()
	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")

	if !*manual {
		go func() {
			time.Sleep(time.Millisecond * 500)
			runTest()
		}()
	} else {
		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. Follow the README commands in another terminal.")
		fmt.Println("Press Ctrl+C to stop.")
	}

	gs.Run()

	// Example usage (every route is guarded by the requireApp middleware, so each
	// dial must carry the X-App: go-spring header; Origin must also match
	// spring.websocket.allowedOrigins, hence the second header):
	//
	// ~ websocat ws://127.0.0.1:9696/echo -H "X-App: go-spring" -H "Origin: http://127.0.0.1:9696"
	// ~ websocat ws://127.0.0.1:9696/json -H "X-App: go-spring" -H "Origin: http://127.0.0.1:9696"  # type {"name":"world"}
	// ~ websocat ws://127.0.0.1:9696/echo                                                          # -> 403 Forbidden
}

func runTest() {
	ctx := context.Background()

	// Carry the X-App header the middleware requires, plus an Origin that
	// matches spring.websocket.allowedOrigins so the upgrader's origin check
	// accepts the handshake.
	authHeader := http.Header{
		"X-App":  []string{"go-spring"},
		"Origin": []string{"http://127.0.0.1:9696"},
	}

	// A dialer that requests the echo.v1 subprotocol so the server-side
	// negotiation (spring.websocket.subprotocols) is exercised end-to-end.
	dialer := *websocket.DefaultDialer
	dialer.Subprotocols = []string{"echo.v1"}

	// Feature 1: text echo on /echo (middleware allowed). Request the
	// server-advertised subprotocol so negotiation is exercised.
	echoConn, _, err := dialer.Dial("ws://127.0.0.1:9696/echo", authHeader)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "Failed to connect /echo")
		os.Exit(1)
	}
	defer echoConn.Close()

	if sp := echoConn.Subprotocol(); sp != "echo.v1" {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("unexpected negotiated subprotocol: %q", sp), "unexpected negotiated subprotocol", log.String("sp", sp))
		os.Exit(1)
	}

	if err = echoConn.WriteMessage(websocket.TextMessage, []byte("Hello, WebSocket!")); err != nil {
		log.Error(ctx, log.TagAppDef, err, "Error sending text message")
		os.Exit(1)
	}
	_, msg, err := echoConn.ReadMessage()
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "Error reading text message")
		os.Exit(1)
	}
	fmt.Println("Response from server:", string(msg))
	if string(msg) != "Hello, WebSocket!" {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("Unexpected text echo: %q", string(msg)), "Unexpected text echo", log.String("msg", string(msg)))
		os.Exit(1)
	}

	// Feature 2: JSON echo on /json.
	jsonConn, _, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:9696/json", authHeader)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "Failed to connect /json")
		os.Exit(1)
	}
	defer jsonConn.Close()

	if err = jsonConn.WriteJSON(EchoRequest{Name: "world"}); err != nil {
		log.Error(ctx, log.TagAppDef, err, "Error sending JSON")
		os.Exit(1)
	}
	var resp EchoResponse
	if err = jsonConn.ReadJSON(&resp); err != nil {
		log.Error(ctx, log.TagAppDef, err, "Error reading JSON")
		os.Exit(1)
	}
	fmt.Println("Response from server:", resp.Message)
	if resp.Message != "Hi, world" {
		log.Error(ctx, log.TagAppDef, fmt.Errorf("Unexpected JSON echo: %q", resp.Message), "Unexpected JSON echo", log.Any("message", resp.Message))
		os.Exit(1)
	}

	// Feature 3a: middleware allows /guard when header is present.
	guardConn, _, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:9696/guard", authHeader)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "Failed to connect /guard with header")
		os.Exit(1)
	}
	guardConn.Close()
	fmt.Println("Response from server: /guard accepted request with X-App header")

	// Feature 3b: middleware rejects /guard when header is missing.
	badConn, badResp, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:9696/guard", nil)
	if err == nil {
		badConn.Close()
		log.Error(ctx, log.TagAppDef, fmt.Errorf("Expected /guard to reject unauthenticated dial, but it succeeded"), "Expected /guard to reject unauthenticated dial, but it succeeded")
		os.Exit(1)
	}
	if badResp == nil || badResp.StatusCode != http.StatusForbidden {
		got := 0
		if badResp != nil {
			got = badResp.StatusCode
		}
		log.Error(ctx, log.TagAppDef, err, "Expected 403 from /guard without header, got status", log.Int("got", got))
		os.Exit(1)
	}
	fmt.Println("Response from server: /guard rejected request without X-App header (status 403)")

	syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

// ----------------------------------------------------------------------------
// Change working directory
// ----------------------------------------------------------------------------

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	err := os.Chdir(execDir)
	if err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
