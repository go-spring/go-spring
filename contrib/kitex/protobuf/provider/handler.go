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

	"github.com/cloudwego/kitex/pkg/klog"
	"github.com/cloudwego/kitex/server"
	etcd "github.com/kitex-contrib/registry-etcd"
	echo "go-spring.org/kitex/protobuf/idl/echo"
	"go-spring.org/kitex/protobuf/idl/echo/echoservice"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
)

func init() {
	// starter-kitex registers nothing: the application exports the server
	// bean, gated on the address like every other gs.Server, and owns the
	// etcd registry address itself (an empty address means no registration).
	gs.Provide(NewServer,
		gs.IndexArg(0, gs.TagArg("${spring.kitex.server}")),
		gs.IndexArg(1, gs.TagArg("${spring.kitex.provider.registry.etcd:=127.0.0.1:2379}")),
	).Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.kitex.server.addr"))
}

// NewServer builds the Kitex server from ${spring.kitex.server}, binds the
// echo service and registers the provider into etcd so the consumer can
// resolve it by service name.
func NewServer(cfg StarterKitex.Config, registryAddr string) (*StarterKitex.Server, error) {
	var opts []server.Option
	if registryAddr != "" {
		r, err := etcd.NewEtcdRegistry([]string{registryAddr})
		if err != nil {
			return nil, err
		}
		opts = append(opts, server.WithRegistry(r))
	}
	return StarterKitex.NewServer(cfg, register, opts...)
}

// register binds EchoServiceImpl to the native Kitex server via the generated
// echoservice.RegisterService.
func register(svr server.Server) error {
	return echoservice.RegisterService(svr, &EchoServiceImpl{})
}

// EchoServiceImpl implements the EchoService interface defined in echo.proto.
type EchoServiceImpl struct{}

// Echo returns the request message unchanged, giving the client a
// deterministic value to assert on.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	klog.CtxInfof(ctx, "echo request: %s", req.Message)
	return &echo.EchoResponse{Message: req.Message}, nil
}
