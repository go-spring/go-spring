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
	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/metrics"
	"dubbo.apache.org/dubbo-go/v3/otel/trace"
	"dubbo.apache.org/dubbo-go/v3/registry"
	"dubbo.apache.org/dubbo-go/v3/server"
	greet "go-spring.org/dubbo-go/jsonrpc/idl"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
)

func init() {
	// The starter registers one server bean per ${spring.dubbo.<name>} entry
	// and no service: this package provides the Driver that assembles the
	// "api" instance, with the registry and observability backends it needs.
	gs.Provide(func() StarterDubbo.Driver { return providerDriver{} }).Name("providerDriver").Caller(1)
}

// providerDriver builds the dubbo-go instance from the entry's config plus
// the options below, and its server.
//
// The registry and the observability backends are dubbo-go
// native instance options: dubbo-go publishes com.example.GreetService into
// etcd, serves Prometheus on :9090 and exports spans to the OTLP endpoint in
// docker-compose.yml.
type providerDriver struct{}

func (providerDriver) CreateServer(_ context.Context, _ string, c StarterDubbo.Config) (*StarterDubbo.Server, error) {
	opts, err := c.InstanceOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts,
		dubbo.WithRegistry(registry.WithEtcdV3(), registry.WithAddress("127.0.0.1:2379")),
		dubbo.WithMetrics(metrics.WithEnabled(), metrics.WithPrometheus(), metrics.WithPrometheusExporterEnabled(),
			metrics.WithPort(9090), metrics.WithPath("/metrics")),
		dubbo.WithTracing(trace.WithEnabled(), trace.WithOtlpGrpcExporter(), trace.WithEndpoint("127.0.0.1:4317"),
			trace.WithInsecure(), trace.WithW3cPropagator(), trace.WithAlwaysMode(), trace.WithRatio(1.0)),
	)
	ins, err := dubbo.NewInstance(opts...)
	if err != nil {
		return nil, err
	}
	svr, err := ins.NewServer()
	if err != nil {
		return nil, err
	}
	return StarterDubbo.NewServer(c, svr), nil
}

// register owns the application services. server.WithInterface publishes the
// provider into etcd under the Java-style dotted interface name; the JSON-RPC
// HTTP path served on the wire is /<interface-name>, and the JSON-RPC "method"
// field carries the method name, so cross-language consumers can hand-craft an
// HTTP POST and invoke the service directly.
func register(svr *server.Server) error {
	return svr.Register(&GreetProvider{}, nil, server.WithInterface(greet.GreetServiceInterface))
}

// GreetProvider implements the JSON-RPC GreetService. As with the classic-Dubbo
// sibling, dubbo-go reflects over exported methods and uses the method name
// (Greet) as the RPC procedure. Parameters and returns are marshalled with
// encoding/json, so any JSON-serializable type works out of the box; there
// is no equivalent to Hessian2 POJO registration table.
type GreetProvider struct{}

// Greet echoes the request name back, giving the consumer a deterministic
// value to assert on.
func (s *GreetProvider) Greet(ctx context.Context, name string) (string, error) {
	return name, nil
}
