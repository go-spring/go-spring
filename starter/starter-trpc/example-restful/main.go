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

// Command example is starter-trpc's RESTful example: one protobuf service
// served over three protocols at once, plus a standard HTTP handler. The tRPC
// protocol, the generic HTTP RPC protocol and RESTful all come from the same
// generated stubs; trpc_go.yaml decides which entry speaks which.
//
// The app self-asserts against the running server and exits non-zero on
// failure.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterTRPC "go-spring.org/starter-trpc"
	greetpb "go-spring.org/starter-trpc/example-restful/idl"
	_ "trpc.group/trpc-go/trpc-filter/recovery"
	trpc "trpc.group/trpc-go/trpc-go"
	"trpc.group/trpc-go/trpc-go/errs"
	thttp "trpc.group/trpc-go/trpc-go/http"
	"trpc.group/trpc-go/trpc-go/restful"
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

// GreeterServiceImpl implements the Greeter service defined in greet.proto.
// It does not know which protocol carried a request: the framework transcodes
// RESTful and generic HTTP into the same protobuf messages.
type GreeterServiceImpl struct{}

func (s *GreeterServiceImpl) Hello(ctx context.Context, req *greetpb.HelloRequest) (*greetpb.HelloReply, error) {
	return &greetpb.HelloReply{Greeting: "Hello, " + req.Name + "!"}, nil
}

// GreetFor receives its fields from three places — path, body and query —
// and answers 201 Created, which only RESTful could express: the status is
// set on the context for the RESTful layer to write.
func (s *GreeterServiceImpl) GreetFor(ctx context.Context, req *greetpb.GreetForRequest) (*greetpb.HelloReply, error) {
	greeting := req.Text
	if req.Style == "loud" {
		greeting = strings.ToUpper(greeting)
	}
	restful.SetStatusCodeOnSucceed(ctx, http.StatusCreated)
	return &greetpb.HelloReply{Greeting: fmt.Sprintf("%s, %s!", greeting, req.User)}, nil
}

// Fail answers with a business error code through errs.New, which is how the
// framework learns about a business failure and reports it.
func (s *GreeterServiceImpl) Fail(ctx context.Context, req *greetpb.HelloRequest) (*greetpb.HelloReply, error) {
	return nil, errs.New(12001, "greeting refused for "+req.Name)
}

func main() {
	smoke.Main(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

const (
	trpcAddr = "127.0.0.1:8002"
	httpAddr = "127.0.0.1:8003"
	restAddr = "127.0.0.1:8004"
	stdAddr  = "127.0.0.1:8005"
)

// runTest walks the same RPC through each protocol. The tRPC call carries no
// option: its target comes from trpc_go.yaml. The HTTP calls are plain
// net/http, as any REST client would make them.
func runTest() {
	ctx := trpc.BackgroundContext()
	proxy := greetpb.NewGreeterClientProxy()

	// The tRPC protocol.
	rsp := hello(ctx, proxy)
	fmt.Println("trpc protocol:", rsp.Greeting)

	// Generic HTTP RPC: the same stubs over HTTP. The URL is the service and
	// method name, and the body is the protobuf message as JSON.
	resp := post("http://"+httpAddr+"/trpc.helloworld.rest.Greeter/Hello", `{"name":"HTTP RPC"}`)
	check("HTTP RPC", resp, 200, `{"greeting":"Hello, HTTP RPC!"}`)

	// RESTful: the HttpRule in greet.proto maps HTTP onto the message.
	resp = post("http://"+restAddr+"/v1/hello", `{"name":"REST body"}`)
	check("RESTful, body", resp, 200, `{"greeting":"Hello, REST body!"}`)

	resp = smoke.Get("http://" + restAddr + "/v1/hello/REST%20path")
	check("RESTful, path", resp, 200, `{"greeting":"Hello, REST path!"}`)

	// Path, body and query string in one request; the handler's 201 comes back
	// as the HTTP status.
	resp = post("http://"+restAddr+"/v1/users/Ada/greetings?style=loud", `"hi"`)
	check("RESTful, path+body+query", resp, 201, `{"greeting":"HI, Ada!"}`)

	// A business error code, as each protocol carries it. errs.New puts it in
	// the message for the tRPC protocol, in the Trpc-Func-Ret response header
	// for the generic HTTP RPC protocol (status 200, no body), and in a JSON
	// error body with status 500 for RESTful.
	_, err := proxy.Fail(ctx, &greetpb.HelloRequest{Name: "trpc"})
	if errs.Code(err) != 12001 {
		smoke.Fail("trpc protocol, Fail: got %v, want code 12001", err)
	}
	fmt.Println("trpc protocol, Fail: code", errs.Code(err))

	resp = post("http://"+httpAddr+"/trpc.helloworld.rest.Greeter/Fail", `{"name":"http"}`)
	if resp.Status != 200 || resp.Body != "" || resp.Header.Get("Trpc-Func-Ret") != "12001" {
		smoke.Fail("HTTP RPC, Fail: got status %d, Trpc-Func-Ret %q, body %q", resp.Status, resp.Header.Get("Trpc-Func-Ret"), resp.Body)
	}
	fmt.Printf("HTTP RPC, Fail: status %d, Trpc-Func-Ret %s, no body\n", resp.Status, resp.Header.Get("Trpc-Func-Ret"))

	// The body is compared as JSON: protojson, which renders it, does not
	// keep its whitespace stable across versions of the protobuf runtime.
	resp = smoke.Get("http://" + restAddr + "/v1/fail/rest")
	var got, want any
	_ = json.Unmarshal([]byte(resp.Body), &got)
	_ = json.Unmarshal([]byte(`{"code":12001,"message":"greeting refused for rest"}`), &want)
	if resp.Status != 500 || !reflect.DeepEqual(got, want) {
		smoke.Fail("RESTful, Fail: got status %d, body %s", resp.Status, resp.Body)
	}
	fmt.Printf("RESTful, Fail: status %d, body %s\n", resp.Status, strings.TrimSpace(resp.Body))

	// Standard HTTP: a handler written exactly as with net/http.
	resp = smoke.Get("http://" + stdAddr + "/healthz")
	check("standard HTTP", resp, 200, "ok")
}

// post sends a JSON body to url.
func post(url, body string) smoke.Resp {
	return smoke.Post(url, "application/json", body)
}

// hello calls Hello over the tRPC protocol, retrying until the server is up:
// the self-test starts with the process, before the container has finished
// wiring.
func hello(ctx context.Context, proxy greetpb.GreeterClientProxy) *greetpb.HelloReply {
	for start := time.Now(); ; {
		rsp, err := proxy.Hello(ctx, &greetpb.HelloRequest{Name: "Go-Spring"})
		if err == nil {
			return rsp
		}
		if time.Since(start) > 5*time.Second {
			smoke.Fail("call Hello over trpc: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func check(what string, resp smoke.Resp, wantCode int, wantBody string) {
	if resp.Status != wantCode || strings.TrimSpace(resp.Body) != wantBody {
		smoke.Fail("%s: got status %d body %s, want status %d body %s", what, resp.Status, resp.Body, wantCode, wantBody)
	}
	fmt.Printf("%s: status %d, body %s\n", what, resp.Status, strings.TrimSpace(resp.Body))
}

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
