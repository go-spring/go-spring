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
	"github.com/gogf/gf/v2/net/gsvc"
	"go-spring.org/goframe/grpc/idl/echo"
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"google.golang.org/grpc"
)

func init() {
	// The component registers nothing; the application exports the server bean
	// and gates it on the address, like every other gs.Server. The etcd address
	// is an application property: an empty value means no registration.
	gs.Provide(NewServer,
		gs.IndexArg(0, gs.TagArg("${spring.goframe.grpc.server}")),
		gs.IndexArg(1, gs.TagArg("${spring.goframe.grpc.server.registry.etcd:=}")),
	).Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.goframe.grpc.server.addr"))
}

// NewServer builds the server from ${spring.goframe.grpc.server}, registers the
// example's service and, when an etcd address is set, installs the goframe
// registry first: grpcx snapshots gsvc.GetRegistry() at construction and
// publishes itself into it on Start.
func NewServer(cfg StarterGoFrameGRPC.Config, etcdAddr string) (*StarterGoFrameGRPC.Server, error) {
	if etcdAddr != "" {
		gsvc.SetRegistry(etcdreg.New(etcdAddr))
	}
	return StarterGoFrameGRPC.NewServer(cfg, register)
}

// EchoServiceImpl implements the EchoService gRPC interface defined in
// idl/echo.proto. UnimplementedEchoServiceServer is embedded per gRPC
// forward-compat guidance so new RPCs added to the IDL do not break the build
// on this side until they are implemented explicitly.
type EchoServiceImpl struct {
	echo.UnimplementedEchoServiceServer
}

// Echo returns the request message unchanged, giving the client a
// deterministic value to assert on.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	return &echo.EchoResponse{Message: req.Message}, nil
}

// register binds EchoServiceImpl onto the raw *grpc.Server via the generated
// echo.RegisterEchoServiceServer.
func register(s grpc.ServiceRegistrar) {
	echo.RegisterEchoServiceServer(s, &EchoServiceImpl{})
}
