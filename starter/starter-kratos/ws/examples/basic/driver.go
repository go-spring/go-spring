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

	kws "github.com/tx7do/kratos-transport/transport/websocket"
	StarterKratosWS "go-spring.org/starter-kratos/ws"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// engine. It is a bean, so a real application's driver would inject whatever
// its routes need here.
type apiDriver struct {
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosWS.Config) (*StarterKratosWS.Server, error) {
	s, err := StarterKratosWS.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	ws := s.WS()
	// WebSocket is message-typed, not RPC-typed: the handler replies
	// asynchronously over the same session.
	kws.RegisterServerMessageHandler(ws, msgType,
		func(sessionID kws.SessionID, req *map[string]string) error {
			return ws.SendMessage(sessionID, msgType, &map[string]string{
				"message": serverTag,
				"echo":    (*req)["message"],
			})
		})
	return s, nil
}
