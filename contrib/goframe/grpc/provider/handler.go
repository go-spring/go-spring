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
	// starter-goframe registers one server bean per ${spring.goframe-grpc.api.<name>}
	// entry and no service: this package provides the Driver that assembles the
	// "api" instance. The Driver is a bean, so it injects the etcd address
	// itself; an empty value means no registration.
	gs.Provide(newProviderDriver,
		gs.IndexArg(0, gs.TagArg("${goframe.provider.registry.etcd:=}")),
	).Name("providerDriver").Caller(1)
}

// newProviderDriver installs the goframe registry the server publishes into
// before any server is built: ghttp and grpcx snapshot gsvc's registry at
// construction, so it must be in place by then.
func newProviderDriver(etcdAddr string) (StarterGoFrameGRPC.Driver, error) {
	if etcdAddr != "" {
		gsvc.SetRegistry(etcdreg.New(etcdAddr))
	}
	return providerDriver{}, nil
}

// providerDriver adds this application's services to the standard assembly.
type providerDriver struct {
	StarterGoFrameGRPC.DefaultDriver
}

func (d providerDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	register(svr.GRPC())
	return svr, nil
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
