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

	"github.com/cloudwego/kitex/server"
	prometheus "github.com/kitex-contrib/monitor-prometheus"
	"github.com/kitex-contrib/obs-opentelemetry/tracing"
	StarterKitex "go-spring.org/starter-kitex"
	"go-spring.org/starter-kitex/examples/observability/kitex_gen/echo/echoservice"
)

// apiDriver is the application's Driver: the native server.Options Kitex is
// configured by and the services registered on the server, in one bean that
// injects what they need.
type apiDriver struct{}

// options is the native option list the server is built with, appended after
// the ones the starter derives from Config.
func (apiDriver) options(c StarterKitex.Config) ([]server.Option, error) {
	opts := []server.Option{
		// The tracer counts server calls and serves /metrics from its own
		// HTTP server. It MUST be created once per process: it registers
		// its path on http.DefaultServeMux.
		server.WithTracer(prometheus.NewServerTracer(metricsAddr, metricsPath, prometheus.WithEnableGoCollector(true))),
	}
	// The server suite adds the OpenTelemetry middleware and the TTHeader /
	// HTTP2 meta handlers that carry the span context; without them a
	// client span and a server span cannot be joined into one trace.
	return append(opts, tracing.NewServerSuite().Options()...), nil
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	opts, err := apiDriver{}.options(c)
	if err != nil {
		return nil, err
	}
	srv, err := StarterKitex.NewServer(c, opts...)
	if err != nil {
		return nil, err
	}
	s := srv.Server()
	if err := echoservice.RegisterService(s, &EchoServiceImpl{}); err != nil {
		return nil, err
	}
	return srv, nil
}
