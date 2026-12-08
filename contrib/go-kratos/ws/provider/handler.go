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

	"github.com/go-kratos/kratos/contrib/registry/etcd/v2"
	"github.com/go-kratos/kratos/v2"
	kws "github.com/tx7do/kratos-transport/transport/websocket"
	v1 "go-spring.org/go-kratos-ws/idl/helloworld/v1"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterKratosWS "go-spring.org/starter-kratos/ws"
	clientv3 "go.etcd.io/etcd/client/v3"
)

// WSHelloMessageType is the application-defined message-type discriminator
// carried in every WebSocket frame's envelope. Unlike proto RPCs, kratos-
// transport WebSocket is a raw framed pipe: server and client MUST agree on
// this integer out of band. Keeping the constant here (mirrored by the
// consumer) is the simplest form of that contract.
const WSHelloMessageType kws.NetMessageType = 1

// WSHelloRequest and WSHelloReply are the WS-side payload shapes. They are
// intentionally NOT the protoc-generated v1.HelloRequest/HelloReply: those
// types carry proto-internal fields that leak into JSON output and would force
// the consumer to depend on the proto package just to hand-craft a text frame.
// Duplicating a two-field struct keeps the WS contract self-contained.
type WSHelloRequest struct {
	Name string `json:"name"`
}

type WSHelloReply struct {
	Message string `json:"message"`
}

func init() {
	// starter-kratos/ws registers nothing: the application exports the
	// server bean, gated on the address like every other gs.Server, and owns
	// the etcd registrar through the native kratos.Option it passes in.
	gs.Provide(NewServer,
		gs.IndexArg(0, gs.TagArg("${spring.kratos.ws.server}")),
		gs.IndexArg(1, gs.TagArg("${kratos.provider.registry.etcd:=127.0.0.1:2379}")),
	).Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.kratos.ws.server.addr"))
}

// NewServer builds the kratos-transport WebSocket server from
// ${spring.kratos.ws.server}, binds the message handler and registers the App
// into etcd (for parity with the http/grpc siblings; the WS consumer dials
// directly). An empty registry address means no registration.
func NewServer(cfg StarterKratosWS.Config, registryAddr string) (*StarterKratosWS.Server, error) {
	var opts []kratos.Option
	if registryAddr != "" {
		cli, err := clientv3.New(clientv3.Config{Endpoints: []string{registryAddr}})
		if err != nil {
			return nil, err
		}
		opts = append(opts, kratos.Registrar(etcd.New(cli)))
	}
	return StarterKratosWS.NewServer(cfg, register, opts...)
}

// register binds WSHelloMessageType to a handler on the kratos-transport WS
// server; the server is message-agnostic.
func register(ws *kws.Server) error {
	greeter := &GreeterService{}
	// WebSocket is message-typed, not RPC-typed. Bind WSHelloMessageType
	// to a handler that reuses GreeterService.SayHello and echoes the
	// reply asynchronously via ws.SendMessage — WS is full-duplex, so
	// unlike request/response transports we don't "return" a value.
	kws.RegisterServerMessageHandler(ws, WSHelloMessageType,
		func(sessionID kws.SessionID, req *WSHelloRequest) error {
			reply, err := greeter.SayHello(context.Background(),
				&v1.HelloRequest{Name: req.Name})
			if err != nil {
				return err
			}
			return ws.SendMessage(sessionID, WSHelloMessageType,
				&WSHelloReply{Message: reply.Message})
		})
	return nil
}

// GreeterService implements the greeting logic, folded directly into the
// handler (matching the flat provider/handler.go shape the other contrib
// examples use).
type GreeterService struct {
	v1.UnimplementedGreeterServer
}

// SayHello echoes the request name back as "Hello <name>", giving the consumer
// a deterministic value to assert on over WebSocket.
func (s *GreeterService) SayHello(ctx context.Context, in *v1.HelloRequest) (*v1.HelloReply, error) {
	log.Info(ctx, log.TagBizDef, "SayHello", log.String("name", in.Name))
	return &v1.HelloReply{Message: "Hello " + in.Name}, nil
}
