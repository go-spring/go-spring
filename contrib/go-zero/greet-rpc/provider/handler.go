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
	greet "greetrpc/idl"

	"github.com/zeromicro/go-zero/core/discov"
	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
)

func init() {
	// starter-go-zero/zrpc registers nothing: the application exports the
	// server bean, gated on the address like every other gs.Server, and owns
	// the etcd publishing through the native configure callback.
	gs.Provide(NewServer,
		gs.IndexArg(0, gs.TagArg("${spring.go-zero.zrpc.server}")),
		gs.IndexArg(1, gs.TagArg("${gozero.provider.registry:=127.0.0.1:2379}")),
		gs.IndexArg(2, gs.TagArg("${gozero.provider.key:=greet.rpc}")),
	).Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.go-zero.zrpc.server.addr"))
}

// NewServer builds the zrpc.RpcServer from ${spring.go-zero.zrpc.server},
// publishes it into etcd under key so the consumer can discover it, and
// registers the GreetProvider on the underlying grpc.Server.
func NewServer(cfg StarterGoZeroZRPC.Config, registryAddr, key string) (*StarterGoZeroZRPC.Server, error) {
	return StarterGoZeroZRPC.NewServer(cfg, register, func(conf *zrpc.RpcServerConf) {
		if registryAddr != "" {
			conf.Etcd = discov.EtcdConf{Hosts: []string{registryAddr}, Key: key}
		}
	})
}

// register binds the GreetProvider to the underlying grpc.Server; the server
// never learns about greet.GreetServer.
func register(grpcServer *grpc.Server) {
	greet.RegisterGreetServer(grpcServer, &GreetProvider{})
}

// GreetProvider implements the greet.GreetServer interface generated from
// greet.proto.
type GreetProvider struct {
	greet.UnimplementedGreetServer
}

// Greet echoes the request name back as the greeting, giving the consumer a
// deterministic value to assert on.
func (s *GreetProvider) Greet(ctx context.Context, req *greet.GreetReq) (*greet.GreetResp, error) {
	return &greet.GreetResp{Greeting: req.Name}, nil
}
