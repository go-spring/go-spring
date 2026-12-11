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

// Command example-tls is the go-zero/zrpc TLS example. zrpc.RpcServerConf has
// no TLS field, so the Driver adds the native grpc.Creds ServerOption through
// RpcServer.AddOptions. The client uses zrpc.WithTransportCredentials, the
// zrpc spelling of grpc.WithTransportCredentials. The app self-asserts a TLS
// call and a rejected plaintext call, then exits non-zero on failure.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func init() {
	// The Driver is a bean so the entry's ${driver} key can select it. It
	// reads the generated certificate paths when CreateServer runs, after
	// main has written them and before the server starts.
	gs.Provide(func() StarterGoZeroZRPC.Driver {
		return tlsDriver{}
	}).Name("tlsDriver").Caller(1)
}

// tlsDriver is the REPLACE shape: it builds the server with its register
// callback and adds the native gRPC transport credentials before the starter
// starts it.
type tlsDriver struct{}

func (tlsDriver) CreateServer(_ context.Context, _ string, c StarterGoZeroZRPC.Config) (*StarterGoZeroZRPC.Server, error) {
	cert, err := tls.LoadX509KeyPair(tlsCertFiles.serverCert, tlsCertFiles.serverKey)
	if err != nil {
		return nil, err
	}

	svr := zrpc.MustNewServer(c.RpcServerConf(), func(s *grpc.Server) {
		s.RegisterService(&greeterServiceDesc, &greetingService{})
	})
	// The native way to serve TLS: a grpc.ServerOption. RpcServerConf has no
	// field for it, so it is added after construction, before Start.
	svr.AddOptions(grpc.Creds(credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
	})))
	return StarterGoZeroZRPC.NewServer(c, svr), nil
}

// greetingService answers with a fixed prefix; the example is about the
// transport, not the business.
type greetingService struct{}

func (s *greetingService) Greet(_ context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	return wrapperspb.String("Hi, " + req.GetValue()), nil
}

// The example declares its service by hand instead of generating it with
// goctl, so the example needs no protoc step. The shape is the one generated
// code uses: a grpc.ServiceDesc plus a method handler that decodes the
// request and calls the service.
const (
	greeterServiceName = "example.v1.Greeter"
	greeterMethod      = "/" + greeterServiceName + "/Greet"
)

type greeterServer interface {
	Greet(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

var greeterServiceDesc = grpc.ServiceDesc{
	ServiceName: greeterServiceName,
	HandlerType: (*greeterServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "Greet", Handler: greetHandler},
	},
	Streams:  []grpc.StreamDesc{},
	Metadata: "example.proto",
}

func greetHandler(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
	req := new(wrapperspb.StringValue)
	if err := dec(req); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(greeterServer).Greet(ctx, req)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: greeterMethod}
	handler := func(ctx context.Context, req any) (any, error) {
		return srv.(greeterServer).Greet(ctx, req.(*wrapperspb.StringValue))
	}
	return interceptor(ctx, req, info, handler)
}

func main() {
	dir, files, err := generateTLSFiles()
	if err != nil {
		fail("generate certificates: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	tlsCertFiles = files
	fmt.Println("certificates written to", dir)

	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "grpcurl -cacert <ca.crt> -d '{\"value\":\"world\"}' 127.0.0.1:8081 example.v1.Greeter/Greet")
}

// runTest asserts the two sides of the TLS switch: a zrpc client with
// transport credentials succeeds, and a plaintext zrpc client fails.
func runTest() {
	pool := x509.NewCertPool()
	caPEM, err := os.ReadFile(tlsCertFiles.caCert)
	if err != nil {
		fail("read CA: %v", err)
	}
	if !pool.AppendCertsFromPEM(caPEM) {
		fail("append CA: no certificate parsed")
	}

	secure, err := zrpc.NewClient(
		zrpc.RpcClientConf{Endpoints: []string{"127.0.0.1:8081"}, Timeout: 2000},
		zrpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			RootCAs:    pool,
			MinVersion: tls.VersionTLS12,
		})),
	)
	if err != nil {
		fail("dial over TLS: %v", err)
	}
	defer func() { _ = secure.Conn().Close() }()

	got, err := callGreet(secure.Conn(), "world")
	if err != nil {
		fail("TLS call: %v", err)
	}
	fmt.Println("Response over TLS:", got.GetValue())
	if got.GetValue() != "Hi, world" {
		fail("unexpected TLS greeting: got %q", got.GetValue())
	}

	// A plaintext zrpc client presents no TLS credentials. The TLS listener
	// rejects the HTTP/2 preface, so the call cannot succeed. NonBlock keeps
	// the dial lazy; the Invoke timeout bounds the failure.
	plain, err := zrpc.NewClient(zrpc.RpcClientConf{
		Endpoints: []string{"127.0.0.1:8081"},
		Timeout:   2000,
		NonBlock:  true,
	})
	if err != nil {
		fmt.Println("plaintext client rejected at dial:", err)
		return
	}
	defer func() { _ = plain.Conn().Close() }()

	if _, err := callGreet(plain.Conn(), "world"); err == nil {
		fail("plaintext call to the TLS listener succeeded")
	} else {
		fmt.Println("plaintext call rejected:", err)
	}
}

func callGreet(conn *grpc.ClientConn, name string) (*wrapperspb.StringValue, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp := new(wrapperspb.StringValue)
	err := conn.Invoke(ctx, greeterMethod, wrapperspb.String(name), resp)
	return resp, err
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory of the application to the directory where
// this source file resides, so conf/app.properties resolves the same however
// the binary is launched.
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
