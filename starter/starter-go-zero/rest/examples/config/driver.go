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
	return []rest.RunOption{
		rest.WithNotFoundHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "custom not found")
		})),
	}, nil
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	opts, err := apiDriver{}.options(c)
	if err != nil {
		return nil, err
	}
	srv, err := StarterGoZeroREST.NewServer(c, nil, opts...)
	if err != nil {
		return nil, err
	}
	s := srv.REST()
	s.AddRoute(rest.Route{Method: http.MethodGet, Path: "/ok", Handler: ok})
	s.AddRoute(rest.Route{Method: http.MethodPost, Path: "/echo", Handler: echo})
	return srv, nil
}
