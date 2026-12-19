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
// Command example is starter-trpc's tracing example. Every tRPC call is
// traced by the opentelemetry filter and exported over OTLP to Jaeger, and
// the handler opens a span of its own inside the framework's. The app
// self-asserts the trace it finds in Jaeger and exits non-zero on failure.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterTRPC "go-spring.org/starter-trpc"
	greetpb "go-spring.org/starter-trpc/example-tracing/idl"
	"go.opentelemetry.io/otel"
	trpc "trpc.group/trpc-go/trpc-go"
	"trpc.group/trpc-go/trpc-go/errs"
	_ "trpc.group/trpc-go/trpc-opentelemetry/oteltrpc"
)

func init() {
	gs.Provide(func() StarterTRPC.Server { return apiServer{} }).Name("trpc")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterTRPC.Config, runtime *inbound.Runtime) (*StarterTRPC.Instance, error) {
	s, err := StarterTRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	greetpb.RegisterGreeterService(s, &GreeterServiceImpl{})
	return s, nil
}

// GreeterServiceImpl implements the Greeter service defined in greet.proto.
type GreeterServiceImpl struct{}

// SayHi opens a span of its own inside the one the tracing filter opened for
// the call, so the trace shows the framework's view and the application's on
// the same timeline. The tracer comes from the global provider the plugin
// installed; the code does not name the backend.
func (s *GreeterServiceImpl) SayHi(ctx context.Context, req *greetpb.SayHiRequest) (*greetpb.SayHiReply, error) {
	ctx, span := otel.Tracer("greet").Start(ctx, "greet.compose")
	defer span.End()

	if req.Name == "fail" {
		return nil, errs.New(12001, "greeting refused")
	}
	return &greetpb.SayHiReply{Greeting: "Hello, " + req.Name + "!"}, nil
}

func main() {
	smoke.Main(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

const (
	jaegerAddr = "http://127.0.0.1:16686"
	// serviceName is what the tracing plugin names the resource: the app and
	// server keys of trpc_go.yaml, joined with a dot.
	serviceName = "go-spring.starter-trpc-example-tracing"
)

// runTest makes two calls — one succeeding, one failing — and reads each
// observation backend back.
func runTest() {
	ctx := trpc.BackgroundContext()
	proxy := greetpb.NewGreeterClientProxy()

	for start := time.Now(); ; {
		if _, err := proxy.SayHi(ctx, &greetpb.SayHiRequest{Name: "Go-Spring"}); err == nil {
			break
		} else if time.Since(start) > 5*time.Second {
			smoke.Fail("call SayHi: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := proxy.SayHi(ctx, &greetpb.SayHiRequest{Name: "fail"}); errs.Code(err) != 12001 {
		smoke.Fail("call SayHi(fail): got %v, want code 12001", err)
	}

	// Jaeger: the trace of a call holds a client span, a server span and the
	// handler's own, and the failed call is flagged as an error.
	for start := time.Now(); ; {
		traces := getBody(jaegerAddr + "/api/traces?service=" + serviceName + "&limit=20")
		if ok, why := checkTraces(traces); ok {
			break
		} else if time.Since(start) > 20*time.Second {
			smoke.Fail("jaeger: %s: %s", jaegerAddr, why)
		}
		time.Sleep(500 * time.Millisecond)
	}
	fmt.Println("jaeger: a trace holds the client, server and handler spans; the failed call is flagged")
}

// checkTraces reports whether the Jaeger response holds what the example
// expects, and why not otherwise. The client span is named after the RPC
// without the leading slash the server span has.
func checkTraces(body string) (bool, string) {
	var rsp struct {
		Traces []struct {
			Spans []struct {
				Name string `json:"operationName"`
				Tags []struct {
					Key   string
					Value any
				} `json:"tags"`
			} `json:"spans"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &rsp); err != nil {
		return false, "cannot parse the response: " + err.Error()
	}
	for _, t := range rsp.Traces {
		var haveClient, haveServer, haveHandler, haveError bool
		for _, s := range t.Spans {
			switch s.Name {
			case "trpc.helloworld.trace.Greeter/SayHi", "/trpc.helloworld.trace.Greeter/SayHi":
				for _, tag := range s.Tags {
					switch {
					case tag.Key == "span.kind" && tag.Value == "client":
						haveClient = true
					case tag.Key == "span.kind" && tag.Value == "server":
						haveServer = true
					case tag.Key == "error" && tag.Value == true:
						haveError = true
					}
				}
			case "greet.compose":
				haveHandler = true
			}
		}
		if haveClient && haveServer && haveHandler && haveError {
			return true, ""
		}
	}
	return false, "no trace holds a client span, a server span, the handler span and an error"
}

// getBody fetches url, a backend's own endpoint, and returns its body.
func getBody(url string) string {
	return smoke.Get(url).Body
}

// init sets the working directory of the application to the directory
// where this source file resides, so the configuration files are found
// next to it. A binary built elsewhere keeps its working directory.
func init() {
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		_ = os.Chdir(filepath.Dir(filename))
	}
}
