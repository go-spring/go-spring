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
	"net/http"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
)

// restDriver is the REST server's Driver: the standard assembly the bundled
// DefaultDriver builds (the native RestConf with the shared ServiceConf
// applied), then this example's routes on it. It is a bean, so the Greeter the
// routes call is injected.
type restDriver struct {
	g *Greeter
}

func (d *restDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	s, err := StarterGoZeroREST.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.REST().AddRoute(rest.Route{
		Method: http.MethodGet,
		Path:   "/greet",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			httpx.OkJson(w, map[string]any{
				"message": d.g.Greet(r.URL.Query().Get("name")),
				"count":   d.g.Count(),
			})
		},
	})
	s.REST().AddRoute(rest.Route{
		Method: http.MethodGet,
		Path:   "/stats",
		Handler: func(w http.ResponseWriter, _ *http.Request) {
			httpx.OkJson(w, map[string]any{
				"count": d.g.Count(),
			})
		},
	})
	return s, nil
}

// zrpcDriver is the zRPC server's Driver. zrpc builds the *grpc.Server when
// the server starts, so the registration is a ServiceRegistrar handed to
// NewServer.
type zrpcDriver struct {
	g *Greeter
}

func (d *zrpcDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	return StarterGoZeroZRPC.NewServer(c, nil, func(_ string, s *grpc.Server) error {
		s.RegisterService(&greeterServiceDesc, &greetingService{greeter: d.g})
		return nil
	})
}
