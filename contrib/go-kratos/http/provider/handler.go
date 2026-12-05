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

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	v1 "go-spring.org/go-kratos-http/idl/helloworld/v1"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
)

func init() {
	// Provide the single-argument ServiceRegister bean starter-kratos/http
	// depends on: it binds GreeterService onto the kratos HTTP transport server.
	// The starter's HttpServer only materializes because this bean exists, and it
	// never learns about v1.GreeterHTTPServer — registration is entirely here.
	gs.Provide(func() StarterKratosHTTP.ServiceRegister {
		return func(hs *khttp.Server) error {
			v1.RegisterGreeterHTTPServer(hs, &GreeterService{})
			return nil
		}
	})
}

// GreeterService implements the GreeterServer interface generated from
// helloworld.proto. The greeting is folded directly into the handler rather
// than the kratos scaffold's internal/{biz,service,data} layering, matching the
// flat provider/handler.go shape the other contrib examples use.
type GreeterService struct {
	v1.UnimplementedGreeterServer
}

// SayHello echoes the request name back as "Hello <name>", giving the consumer
// a deterministic value to assert on over HTTP.
func (s *GreeterService) SayHello(ctx context.Context, in *v1.HelloRequest) (*v1.HelloReply, error) {
	// Business log line, emitted through go-spring's log module (configured as a
	// JSON FileLogger in provider/conf/app.properties). kratos' own framework
	// logs are bridged into the same pipeline by starter-kratos.
	log.Info(ctx, log.TagBizDef, "SayHello", log.String("name", in.Name))
	return &v1.HelloReply{Message: "Hello " + in.Name}, nil
}
