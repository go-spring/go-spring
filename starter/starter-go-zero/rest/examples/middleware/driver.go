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
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

// apiDriver is the application's Driver: the native options the server is
// built with and the services or routes mounted on it, in one bean that
// injects what they need.
type apiDriver struct {
}

// options is the native option list the server is built with, appended after
// the ones the starter derives from Config.
func (apiDriver) options(c StarterGoZeroREST.Config) ([]rest.RunOption, error) {
	return nil, nil
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	srv, err := StarterGoZeroREST.NewServer(c, nil)
	if err != nil {
		return nil, err
	}
	s := srv.REST()
	// Use appends to go-zero's own chain. The built-in recovery wraps
	// the application's middleware, so a panic below is recovered
	// natively.
	s.Use(counting)
	s.Use(requestID)

	s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/greet", Handler: greet})
	s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/panic", Handler: boom})
	return srv, nil
}
