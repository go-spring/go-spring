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

// Command provider registers an HTTP instance and serves /greet. The e2e-http
// consumer discovers it through a real registry, picks it with loadbalance,
// and calls this endpoint.
package main

import (
	"context"
	"fmt"
	"net/http"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-discovery-nacos"
	StarterHTTPServer "go-spring.org/starter-http/server"
)

func init() {
	gs.Provide(func() StarterHTTPServer.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this provider's route on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterHTTPServer.Config,
	runtime *inbound.Runtime) (*StarterHTTPServer.Instance, error) {
	s, err := StarterHTTPServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.ServeMux.HandleFunc("/greet", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"servedBy":"e2e-http","addr":%q}`, config.Addr)
	})
	return s, nil
}

func main() {
	// Nothing to assert here, the consumer calls this provider. Block until
	// the application stops, so that Main keeps it running.
	smoke.Run(func(ctx context.Context) { <-ctx.Done() })
}
