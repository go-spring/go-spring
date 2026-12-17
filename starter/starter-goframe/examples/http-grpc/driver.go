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

	"github.com/gogf/gf/v2/net/ghttp"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

// httpDriver is the HTTP server's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes on it. It is a bean, so
// the shared Greeter the routes call is injected.
type httpDriver struct {
	g *Greeter
}

func (d *httpDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	s, err := StarterGoFrameHTTP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
		group.GET("/greet", func(r *ghttp.Request) {
			r.Response.WriteJson(map[string]any{
				"message": d.g.Greet(r.Get("name").String()),
				"count":   d.g.Count(),
			})
		})
		group.GET("/stats", func(r *ghttp.Request) {
			r.Response.WriteJson(map[string]any{
				"count": d.g.Count(),
			})
		})
	})
	return s, nil
}

// grpcDriver is the gRPC server's Driver, built on the same shared Greeter.
type grpcDriver struct {
	g *Greeter
}

func (d *grpcDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	s, err := StarterGoFrameGRPC.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.GRPC().RegisterService(&greeterServiceDesc, &greetingService{greeter: d.g})
	return s, nil
}
