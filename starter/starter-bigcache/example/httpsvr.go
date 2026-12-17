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
 */package main

import (
	"context"

	StarterHTTPServer "go-spring.org/starter-http-server"
)

// httpDriver is the net/http server's Driver: the standard assembly from the
// bundled DefaultDriver, with the mux main registered the HTTP handlers on
// set as the server's handler. (The cache's own Driver is driver.go.)
type httpDriver struct{}

func (httpDriver) CreateServer(ctx context.Context, name string, c StarterHTTPServer.Config) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.SetHandler(webMux)
	return s, nil
}
