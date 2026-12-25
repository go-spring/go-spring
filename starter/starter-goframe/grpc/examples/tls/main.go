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

// Command tls is the goframe/gRPC TLS example. TLS is native gRPC code, so it
// belongs to the Server bean: it hands grpc.Creds with the server key to
// NewInstance as a grpc.ServerOption. The client trusts the example CA; a
// plaintext client is rejected. The app self-asserts and exits non-zero on
// failure.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/certs"
	"go-spring.org/spring/gs"
	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"go-spring.org/starter-goframe/grpc/helloworld"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// tlsFiles are the generated certificates, written by certs.Write before the
// application starts; conf/app.properties names the same paths.
var tlsFiles certs.Files

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.goframe-grpc.api).
	// The Server reads the generated certificate paths when the server is
	// constructed, after main has written them and before it starts, hands
	// the native transport credentials to NewInstance, and registers the
	// service on the native registrar. The service is declared by hand so
	// the example needs no protoc step.
	gs.Provide(func() StarterGoFrameGRPC.Server { return apiServer{} }).Name("api")
}

// apiServer registers this example's service on a server built by NewInstance.
type apiServer struct{}

// tlsOptions loads the generated server pair and returns the native
// credentials option, appended after the ones Config derives.
func tlsOptions() ([]grpc.ServerOption, error) {
	cert, err := tls.LoadX509KeyPair("certs/server.crt", "certs/server.key")
	if err != nil {
		return nil, err
	}
	return []grpc.ServerOption{grpc.Creds(credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}))}, nil
}

func (apiServer) Build(ctx context.Context, name string, config StarterGoFrameGRPC.Config,
	runtime *inbound.Runtime) (*StarterGoFrameGRPC.Instance, error) {
	opts, err := tlsOptions()
	if err != nil {
		return nil, err
	}
	s, err := StarterGoFrameGRPC.NewInstance(config, opts...)
	if err != nil {
		return nil, err
	}
	helloworld.Register(s.GRPC, &greetingService{})
	return s, nil
}

// greetingService answers with a fixed prefix; the example is about transport,
// not business logic.
type greetingService struct{}

func (s *greetingService) Greet(_ context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	return wrapperspb.String("Hi, " + req.GetValue()), nil
}

// The shape generated gRPC code uses: a grpc.ServiceDesc plus a method handler
// that decodes the request and calls the service.
const (
	addr = "127.0.0.1:18444"
)

func main() {
	var err error
	if tlsFiles, err = certs.Write("certs", certs.Options{RogueCA: true}); err != nil {
		smoke.Fail("write certificates: %v", err)
	}
	fmt.Println("certificates written to certs/")

	smoke.Main(func() {
		smoke.WaitPort(addr, 5*time.Second)
		runTest()
	}, "grpcurl -cacert certs/ca.crt -d '{\"value\":\"world\"}' 127.0.0.1:18444 example.v1.Greeter/Greet")

	smoke.AssertPortClosed(addr)
	fmt.Println("TLS listener is closed after shutdown")
}

// runTest asserts both sides of the TLS switch: a client trusting the example
// CA succeeds, and a plaintext client cannot call the service.
func runTest() {
	pool := x509.NewCertPool()
	caPEM, err := os.ReadFile("certs/ca.crt")
	if err != nil {
		smoke.Fail("read CA: %v", err)
	}
	if !pool.AppendCertsFromPEM(caPEM) {
		smoke.Fail("append CA: no certificate parsed")
	}

	secure, err := grpc.NewClient(addr, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		RootCAs:    pool,
		MinVersion: tls.VersionTLS12,
	})))
	if err != nil {
		smoke.Fail("dial over TLS: %v", err)
	}
	defer func() { _ = secure.Close() }()

	// grpc dials lazily; retry the call until the listener is up.
	resp := waitGreet(secure, "world")
	if resp.GetValue() != "Hi, world" {
		smoke.Fail("unexpected TLS greeting: got %q", resp.GetValue())
	}
	fmt.Println("Response over TLS:", resp.GetValue())

	// A plaintext client presents no TLS credentials. The TLS listener rejects
	// the HTTP/2 preface, so the call cannot succeed.
	plain, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		smoke.Fail("dial plaintext: %v", err)
	}
	defer func() { _ = plain.Close() }()
	if _, err := callGreet(plain, "world", 2*time.Second); err == nil {
		smoke.Fail("plaintext call to the TLS listener succeeded")
	} else {
		fmt.Println("plaintext call rejected:", err)
	}

	// The rejected call did not affect the server.
	if got := waitGreet(secure, "again").GetValue(); got != "Hi, again" {
		smoke.Fail("TLS call after rejection: got %q", got)
	}
	fmt.Println("TLS still serving after the rejected plaintext call")
}

// waitGreet retries until the call succeeds, because the listener is bound
// asynchronously by the starter's Run.
func waitGreet(conn *grpc.ClientConn, name string) *wrapperspb.StringValue {
	var resp *wrapperspb.StringValue
	smoke.Retry(func() error {
		var err error
		resp, err = callGreet(conn, name, time.Second)
		return err
	}, 5*time.Second, "Greet("+name+")")
	return resp
}

func callGreet(conn *grpc.ClientConn, name string, timeout time.Duration) (*wrapperspb.StringValue, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return helloworld.Greet(ctx, conn, name, nil)
}
