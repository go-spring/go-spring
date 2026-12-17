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
	"os"
	"path/filepath"

	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
)

// apiDriver is the application's Driver: the native gRPC options the server is
// built with and the services registered on it, in one bean that injects what
// they need. zrpc builds the *grpc.Server when the server starts, so the
// registration is a ServiceRegistrar handed to NewServer, not code that runs here.
type apiDriver struct {
}

// options is the native option list the server is built with.
func (apiDriver) options(c StarterGoZeroZRPC.Config) ([]grpc.ServerOption, error) {
	if err := os.MkdirAll(filepath.Dir(traceFile), 0o755); err != nil {
		return nil, err
	}
	if err := os.Remove(traceFile); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return nil, nil
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	opts, err := apiDriver{}.options(c)
	if err != nil {
		return nil, err
	}
	register := func(_ string, s *grpc.Server) error {
		s.RegisterService(&greeterServiceDesc, &greetingService{})
		return nil
	}
	return StarterGoZeroZRPC.NewServer(c, nil, register, opts...)
}
