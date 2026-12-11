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
	// starter-go-zero/zrpc registers one server bean per ${spring.go-zero-zrpc.<name>}
	// entry and no service: this package provides the Driver that assembles the
	// "api" instance. zrpc has no registration handle, so the Driver builds the
	// server itself; it is a bean, so it injects the etcd publishing settings.
	gs.Provide(newProviderDriver,
		gs.IndexArg(0, gs.TagArg("${gozero.provider.registry:=127.0.0.1:2379}")),
		gs.IndexArg(1, gs.TagArg("${gozero.provider.key:=greet.rpc}")),
	).Name("providerDriver").Caller(1)
}

// newProviderDriver builds the Driver with the etcd settings the provider
// publishes under; an empty address means no registration.
func newProviderDriver(registryAddr, key string) (StarterGoZeroZRPC.Driver, error) {
	return providerDriver{registryAddr: registryAddr, key: key}, nil
}

// providerDriver builds the zrpc server from the entry's config plus the etcd
// publishing, and registers the service while building.
type providerDriver struct {
	registryAddr, key string
}

func (d providerDriver) CreateServer(_ context.Context, _ string, c StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	rc := c.RpcServerConf()
	if d.registryAddr != "" {
		rc.Etcd = discov.EtcdConf{Hosts: []string{d.registryAddr}, Key: d.key}
	}
	return StarterGoZeroZRPC.NewServer(c, zrpc.MustNewServer(rc, register)), nil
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
