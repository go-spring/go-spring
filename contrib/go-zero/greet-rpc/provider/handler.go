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

	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
)

func init() {
	// starter-go-zero/zrpc registers no service: this package provides the
	// RegisterFunc. The etcd publishing settings are native RpcServerConf
	// fields, so they live in conf/zrpc.yaml; starter-go-zero/zrpc loads that
	// file with go-zero's own conf.Load.
	gs.Provide(func() StarterGoZeroZRPC.RegisterFunc {
		return func(name string, s *grpc.Server) error {
			register(s)
			return nil
		}
	}).Caller(1)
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
