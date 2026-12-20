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

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/governance/dataplane/outbound"
	StarterHTTPServer "go-spring.org/starter-http-server"
)

// apiDriver is the net/http server's Driver: the standard assembly from the
// bundled DefaultDriver, then the two replicas' routes on its mux.
type apiDriver struct {
	runtime *outbound.Runtime
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, config, runtime)
	if err != nil {
		return nil, err
	}
	out := d.runtime
	// Handlers A and B model two replicas of a service: they share NO
	// in-process state. Each gets its own executor handle for the same
	// service label, and both draw on the one Redis-backed counter store
	// this process contributed, so the budget is global.
	mux := s.ServeMux()
	mux.Handle("/a/", serve(executor(out)))
	mux.Handle("/b/", serve(executor(out)))
	return s, nil
}
