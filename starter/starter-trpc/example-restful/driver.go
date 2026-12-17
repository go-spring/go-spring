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
	"io"
	"net/http"

	StarterTRPC "go-spring.org/starter-trpc"
	greetpb "go-spring.org/starter-trpc/example-restful/idl"
	_ "trpc.group/trpc-go/trpc-filter/recovery"
	thttp "trpc.group/trpc-go/trpc-go/http"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds (the server the trpc_go.yaml describes), then this
// example's services registered on it. It is a bean, so a real application's
// driver would inject whatever its services need here.
type apiDriver struct {
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterTRPC.Config) (*StarterTRPC.Server, error) {
	s, err := StarterTRPC.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	svc := &GreeterServiceImpl{}

	// One registration serves every entry: the server hands the
	// service description to all of its services, and each picks the
	// part its protocol needs — the unary handlers for trpc and http,
	// the RESTful bindings for restful.
	greetpb.RegisterGreeterService(s, svc)

	// The standard HTTP entry takes plain handlers, as net/http does.
	thttp.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) error {
		_, _ = io.WriteString(w, "ok")
		return nil
	})
	thttp.RegisterNoProtocolService(s.Service("trpc.helloworld.rest.Static"))
	return s, nil
}
