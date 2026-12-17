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

	StarterHTTPServer "go-spring.org/starter-http-server"
	StarterLuaFilter "go-spring.org/starter-lua-filter"
)

// apiDriver is the net/http server's Driver: the standard assembly from the
// bundled DefaultDriver, the business routes on its mux, and the mux wrapped
// by the Lua filter through SetHandler so the filter sits in front of every
// route.
type apiDriver struct {
	guard *StarterLuaFilter.Filter
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterHTTPServer.Config) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	guardFilter = d.guard
	mux := s.ServeMux()
	mux.HandleFunc("/hello", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})
	mux.HandleFunc("/admin", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("admin ok"))
	})
	s.SetHandler(d.guard.Wrap(s.ServeMux()))
	return s, nil
}
