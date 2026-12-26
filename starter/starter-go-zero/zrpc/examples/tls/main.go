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
	"time"

	"github.com/zeromicro/go-zero/zrpc"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/certs"
	"go-spring.org/spring/gs"
	StarterGoZeroZRPC "go-spring.org/starter-go-zero/zrpc"
	"go-spring.org/starter-go-zero/zrpc/helloworld"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// tlsFiles are the generated certificates, written by certs.Write before the
// application starts.
var tlsFiles certs.Files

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
	cert, err := tls.LoadX509KeyPair(tlsFiles.ServerCert, tlsFiles.ServerKey)
	if err != nil {
		return nil, err
	}
	register := func(_ string, s *grpc.Server) error {
		helloworld.Register(s, &greetingService{})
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

func main() {
	// A temp dir, not certs/: conf/rpc.yaml is a native file, so the paths
	// cannot be named in it ahead of time.
	dir, err := os.MkdirTemp("", "go-spring-go-zero-zrpc-tls-")
	if err != nil {
		smoke.Fail("create certificate directory: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if tlsFiles, err = certs.Write(dir, certs.Options{DNS: []string{"localhost"}}); err != nil {
		smoke.Fail("generate certificates: %v", err)
	}

	smoke.Run(runTest, "grpcurl -cacert <ca.crt> -d '{\"value\":\"world\"}' 127.0.0.1:8081 example.v1.Greeter/Greet")
}

// runTest asserts the two sides of the TLS switch: a zrpc client with
// transport credentials succeeds, and a plaintext zrpc client fails.
//
// The parameter is what the self-test is given: the address the
// spring.go-zero-zrpc entry listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.go-zero-zrpc.addr}"`
}) {
	pool := x509.NewCertPool()
	caPEM, err := os.ReadFile(tlsFiles.CA)
	if err != nil {
		smoke.Fail("read CA: %v", err)
	}
	if !pool.AppendCertsFromPEM(caPEM) {
		smoke.Fail("append CA: no certificate parsed")
	}

	secure, err := zrpc.NewClient(
		zrpc.RpcClientConf{Endpoints: []string{ts.Addr}, Timeout: 2000},
		zrpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			RootCAs:    pool,
			MinVersion: tls.VersionTLS12,
		})),
	)
	if err != nil {
		smoke.Fail("dial over TLS: %v", err)
	}
	defer func() { _ = secure.Conn().Close() }()

	got, err := callGreet(ctx, secure.Conn(), "world")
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
		Endpoints: []string{ts.Addr},
		Timeout:   2000,
		NonBlock:  true,
	})
	if err != nil {
		fmt.Println("plaintext client rejected at dial:", err)
		return
	}
	defer func() { _ = plain.Conn().Close() }()

	if _, err := callGreet(ctx, plain.Conn(), "world"); err == nil {
		smoke.Fail("plaintext call to the TLS listener succeeded")
	} else {
		fmt.Println("plaintext call rejected:", err)
	}
}

func callGreet(ctx context.Context, conn *grpc.ClientConn, name string) (*wrapperspb.StringValue, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return helloworld.Greet(ctx, conn, name, nil)
}
