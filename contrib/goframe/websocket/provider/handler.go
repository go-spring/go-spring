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
	etcdreg "github.com/gogf/gf/contrib/registry/etcd/v2"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gsvc"
	"go-spring.org/spring/gs"
	StarterGoFrameWS "go-spring.org/starter-goframe/ws"
)

func init() {
	// The component registers nothing; the application exports the server bean
	// and gates it on the address, like every other gs.Server. The etcd address
	// is an application property: an empty value means no registration.
	gs.Provide(NewServer,
		gs.IndexArg(0, gs.TagArg("${spring.goframe.ws.server}")),
		gs.IndexArg(1, gs.TagArg("${spring.goframe.ws.server.registry.etcd:=}")),
	).Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.ws.server.addr"))
}

// NewServer builds the server from ${spring.goframe.ws.server}, binds the
// example's upgrade route and, when an etcd address is set, installs the
// goframe registry first: ghttp snapshots gsvc.GetRegistry() at construction
// and publishes itself into it on Start.
func NewServer(cfg StarterGoFrameWS.Config, etcdAddr string) (*StarterGoFrameWS.Server, error) {
	if etcdAddr != "" {
		gsvc.SetRegistry(etcdreg.New(etcdAddr))
	}
	return StarterGoFrameWS.NewServer(cfg, register)
}

// register binds /echo onto the raw *ghttp.Server.
func register(s *ghttp.Server) {
	s.BindHandler("/echo", echoHandler)
}

// echoHandler is the /echo route bound in register above. It
// is a plain ghttp handler that promotes the connection to WebSocket. This is
// the *entire* transport difference vs the http sibling: instead of writing a
// response body, it calls r.WebSocket() to swap the HTTP connection for a
// gorilla-backed WebSocket, then runs a read/echo loop on it. Any HTTP-level
// middleware, timeouts and gsvc registration continue to apply to the initial
// handshake request.
func echoHandler(r *ghttp.Request) {
	ws, err := r.WebSocket()
	if err != nil {
		// Handshake failed (bad headers, wrong method, etc). ghttp has
		// already written a 4xx; nothing more to do.
		return
	}
	defer ws.Close()
	for {
		msgType, data, err := ws.ReadMessage()
		if err != nil {
			// Client closed the connection or the network broke; end the
			// echo loop. ws.Close() runs via defer.
			return
		}
		// Echo the frame back verbatim — same message type, same payload —
		// giving the consumer a deterministic value to assert on.
		if err := ws.WriteMessage(msgType, data); err != nil {
			return
		}
	}
}
