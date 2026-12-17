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

	StarterGRPCServer "go-spring.org/starter-grpc-server"
	"go-spring.org/starter-grpc-server/example/idl/proto"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds (sizes, keepalive, TLS from Config), then this
// example's services registered on it. It is a bean, so a real application's
// driver would inject whatever its services need here.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGRPCServer.Config) (*StarterGRPCServer.Server, error) {
	s, err := StarterGRPCServer.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	svr := s.GRPC()
	hs := health.NewServer()
	healthpb.RegisterHealthServer(svr, hs)
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	proto.RegisterEchoServiceServer(svr, &Controller{})
	return s, nil
}
