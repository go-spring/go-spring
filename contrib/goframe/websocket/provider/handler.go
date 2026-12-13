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
	etcdreg "github.com/gogf/gf/contrib/registry/etcd/v2"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gsvc"
	"go-spring.org/spring/gs"
	StarterGoFrameWS "go-spring.org/starter-goframe/ws"
)

func init() {
	// This package provides the RegisterFunc that binds this service on the
	// "api" instance. Its constructor injects the etcd address and installs the
	// goframe registry BEFORE the server is built: ghttp snapshots gsvc's
	// registry at construction, so it must be in place by then.
	gs.Provide(newProviderRegister,
		gs.IndexArg(0, gs.TagArg("${goframe.provider.registry.etcd:=}")),
	).Name("providerRegister").Caller(1)
}

// newProviderRegister installs the goframe registry the server publishes into,
// then returns the RegisterFunc that binds /echo on the raw server.
func newProviderRegister(etcdAddr string) (StarterGoFrameWS.RegisterFunc, error) {
	if etcdAddr != "" {
		gsvc.SetRegistry(etcdreg.New(etcdAddr))
	}
	return func(_ string, s *StarterGoFrameWS.Server) error {
		s.WS().BindHandler("/echo", echoHandler)
		return nil
	}, nil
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
