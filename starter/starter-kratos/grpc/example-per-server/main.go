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

// Command example-per-server shows the PER-SERVER registration shape for the
// kratos gRPC starter: two instances, each selecting its own NAMED RegisterFunc
// bean via ${register-func}. Each bean registers a small hand-written
// (code-gen-free) "ps.Tag" unary service that answers with its instance tag, so
// the client can prove which bean each instance ran.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/spring/gs"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func init() {
	gs.Provide(func() StarterKratosGRPC.RegisterFunc {
		return func(_ string, s *StarterKratosGRPC.Server) error {
			s.GRPC().RegisterService(&tagDesc, tagImpl{tag: "api"})
			return nil
		}
	}).Name("apiRegister").Caller(1)

	gs.Provide(func() StarterKratosGRPC.RegisterFunc {
		return func(_ string, s *StarterKratosGRPC.Server) error {
			s.GRPC().RegisterService(&tagDesc, tagImpl{tag: "admin"})
			return nil
		}
	}).Name("adminRegister").Caller(1)
}

// tagSvc is the handler interface grpc.RegisterService requires; tagImpl
// implements it to carry the instance tag.
type tagSvc interface{ Tag() string }

type tagImpl struct{ tag string }

func (t tagImpl) Tag() string { return t.tag }

// tagDesc is a hand-written unary service (no code generation). Its request and
// response are google.protobuf.StringValue, so the client calls it with the
// stock proto codec.
var tagDesc = grpc.ServiceDesc{
	ServiceName: "ps.Tag",
	HandlerType: (*tagSvc)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Get",
		Handler: func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
			in := new(wrapperspb.StringValue)
			if err := dec(in); err != nil {
				return nil, err
			}
			return wrapperspb.String(srv.(tagSvc).Tag()), nil
		},
	}},
	Metadata: "ps_tag.proto",
}

const (
	apiAddr   = "127.0.0.1:18051"
	adminAddr = "127.0.0.1:18052"
)

func main() {
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "grpcurl -plaintext -d '{}' 127.0.0.1:18051 ps.Tag/Get")
}

func runTest() {
	assertTag(apiAddr, "api")
	assertTag(adminAddr, "admin")
}

func assertTag(addr, want string) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fail("dial %s: %v", addr, err)
	}
	defer conn.Close()

	resp := new(wrapperspb.StringValue)
	for start := time.Now(); ; {
		err = conn.Invoke(context.Background(), "/ps.Tag/Get", &wrapperspb.StringValue{}, resp)
		if err == nil || time.Since(start) > 5*time.Second {
			if err != nil {
				fail("call %s: %v", addr, err)
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := resp.GetValue(); got != want {
		fail("%s answered %q, want %q (wrong RegisterFunc bean selected)", addr, got, want)
	}
	fmt.Printf("%s -> %s\n", addr, want)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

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
