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

// Command examples/tls is the go-zero/zrpc TLS example. zrpc.RpcServerConf has
// no TLS field, so the Server bean hands the native grpc.Creds ServerOption to
// NewInstance. The client uses zrpc.WithTransportCredentials, the zrpc
// spelling of grpc.WithTransportCredentials. The app self-asserts a TLS call
// and a rejected plaintext call, then exits non-zero on failure.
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
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func init() {
	// The Server bean reads the generated certificate paths when the server
	// is constructed, after main has written them and before it starts, and
	// hands the native transport credentials to NewInstance. It registers the
	// service.
	gs.Provide(func() StarterGoZeroZRPC.Server { return apiServer{} }).Name("go-zero-zrpc")
}

// apiServer hands the TLS credentials to a server built by NewInstance and
// registers this example's service. zrpc builds the *grpc.Server when the
// server starts, so the registration is a ServiceRegistrar handed to
// NewInstance, not code that runs here.
type apiServer struct{}

func (apiServer) Build(_ context.Context, _ string, config StarterGoZeroZRPC.Config, _ *inbound.Runtime) (*StarterGoZeroZRPC.Instance, error) {
	cert, err := tls.LoadX509KeyPair(tlsCertFiles.serverCert, tlsCertFiles.serverKey)
	if err != nil {
		return nil, err
	}
	register := func(_ string, s *grpc.Server) error {
		s.RegisterService(&greeterServiceDesc, &greetingService{})
		return nil
	}
	return StarterGoZeroZRPC.NewInstance(config, nil, register, grpc.Creds(credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
	})))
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
		smoke.Fail("generate certificates: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	tlsCertFiles = files
	fmt.Println("certificates written to", dir)

	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
		fmt.Println("SMOKE OK")
	}, "grpcurl -cacert <ca.crt> -d '{\"value\":\"world\"}' 127.0.0.1:8081 example.v1.Greeter/Greet")
}

// runTest asserts the two sides of the TLS switch: a zrpc client with
// transport credentials succeeds, and a plaintext zrpc client fails.
func runTest() {
	pool := x509.NewCertPool()
	caPEM, err := os.ReadFile(tlsCertFiles.caCert)
	if err != nil {
		smoke.Fail("read CA: %v", err)
	}
	if !pool.AppendCertsFromPEM(caPEM) {
		smoke.Fail("append CA: no certificate parsed")
	}

	secure, err := zrpc.NewClient(
		zrpc.RpcClientConf{Endpoints: []string{"127.0.0.1:8081"}, Timeout: 2000},
		zrpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			RootCAs:    pool,
			MinVersion: tls.VersionTLS12,
		})),
	)
	if err != nil {
		smoke.Fail("dial over TLS: %v", err)
	}
	defer func() { _ = secure.Conn().Close() }()

	got, err := callGreet(secure.Conn(), "world")
	if err != nil {
		smoke.Fail("TLS call: %v", err)
	}
	fmt.Println("Response over TLS:", got.GetValue())
	if got.GetValue() != "Hi, world" {
		smoke.Fail("unexpected TLS greeting: got %q", got.GetValue())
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
		smoke.Fail("plaintext call to the TLS listener succeeded")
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
