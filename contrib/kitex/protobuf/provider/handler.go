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
	// starter-kitex builds one server from ${spring.kitex} and registers no
	// service. This package contributes both extension points: an OptionsFunc
	// that installs the etcd registry and a RegisterFunc that binds the echo
	// service. The registry address is injected into the OptionsFunc's
	// constructor (an empty address means no registration).
	gs.Provide(newProviderOptions,
		gs.IndexArg(0, gs.TagArg("${spring.kitex.provider.registry.etcd:=127.0.0.1:2379}")),
	).Caller(1)
	gs.Provide(func() StarterKitex.RegisterFunc {
		return func(_ string, s server.Server) error {
			return echoservice.RegisterService(s, &EchoServiceImpl{})
		}
	}).Caller(1)
}

// newProviderOptions builds the OptionsFunc that publishes the provider into
// etcd, so the consumer can resolve it by service name. An empty registry
// address means no registration: the server serves clients that dial it
// directly.
func newProviderOptions(registryAddr string) (StarterKitex.OptionsFunc, error) {
	if registryAddr == "" {
		return func(StarterKitex.Config) ([]server.Option, error) { return nil, nil }, nil
	}
	r, err := etcd.NewEtcdRegistry([]string{registryAddr})
	if err != nil {
		return nil, err
	}
	return func(StarterKitex.Config) ([]server.Option, error) {
		return []server.Option{server.WithRegistry(r)}, nil
	}, nil
}

// EchoServiceImpl implements the EchoService interface defined in echo.proto.
type EchoServiceImpl struct{}

// Echo returns the request message unchanged, giving the client a
// deterministic value to assert on.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	klog.CtxInfof(ctx, "echo request: %s", req.Message)
	return &echo.EchoResponse{Message: req.Message}, nil
}
