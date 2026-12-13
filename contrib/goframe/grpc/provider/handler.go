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
)

func init() {
	// This package provides the RegisterFunc that registers this service on the
	// "api" instance. Its constructor injects the etcd address and installs the
	// goframe registry BEFORE the server is built: grpcx snapshots gsvc's
	// registry at construction, so it must be in place by then.
	gs.Provide(newProviderRegister,
		gs.IndexArg(0, gs.TagArg("${goframe.provider.registry.etcd:=}")),
	).Name("providerRegister").Caller(1)
}

// newProviderRegister installs the goframe registry the server publishes into,
// then returns the RegisterFunc that binds EchoServiceImpl.
func newProviderRegister(etcdAddr string) (StarterGoFrameGRPC.RegisterFunc, error) {
	if etcdAddr != "" {
		gsvc.SetRegistry(etcdreg.New(etcdAddr))
	}
	return func(_ string, s *StarterGoFrameGRPC.Server) error {
		echo.RegisterEchoServiceServer(s.GRPC(), &EchoServiceImpl{})
		return nil
	}, nil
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
