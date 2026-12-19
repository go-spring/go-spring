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

// Command example-tls shows TLS and mutual TLS configured in trpc_go.yaml:
// the server entry names its certificate pair and the CA that signs client
// certificates, the client entry names its own pair and the CA that signs the
// server certificate. The certificates are generated at startup, so nothing
// secret is committed and nothing expires.
//
// The app self-asserts against the running server and exits non-zero on
// failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterTRPC "go-spring.org/starter-trpc"
	greet "go-spring.org/starter-trpc/example-tls/idl"
	trpc "trpc.group/trpc-go/trpc-go"
	"trpc.group/trpc-go/trpc-go/client"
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
	greet.RegisterGreetServiceService(s, &GreetServiceImpl{})
	return s, nil
}

// GreetServiceImpl implements the GreetService defined in greet.proto.
type GreetServiceImpl struct{}

// Greet returns a greeting for the request name.
func (s *GreetServiceImpl) Greet(ctx context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	return &greet.GreetResponse{Greeting: "Hello, " + req.Name + "!"}, nil
}

func main() {
	if err := writeCerts(); err != nil {
		smoke.Fail("write certificates: %v", err)
	}
	smoke.Main(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest exercises the two directions of the file's TLS configuration. The
// first call goes through the generated proxy with no option: the address,
// the client certificate pair and the CA all come from trpc_go.yaml. The
// following calls pass a [client.Option] that overrides one piece of that
// configuration, which is how a negative case is built without a second node.
func runTest() {
	ctx := trpc.BackgroundContext()
	proxy := greet.NewGreetServiceClientProxy()

	// The server serves once the container is ready; the file's 1s client
	// timeout bounds each attempt.
	var rsp *greet.GreetResponse
	var err error
	for start := time.Now(); ; {
		rsp, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "Go-Spring"})
		if err == nil {
			break
		}
		if time.Since(start) > 5*time.Second {
			smoke.Fail("call over mutual TLS: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	fmt.Println("mutual TLS call succeeded:", rsp.Greeting)

	// The server verifies the client certificate: a client that presents
	// none is rejected in the handshake. The option replaces the client
	// pair the file configured with an empty one, keeping the CA.
	// The connection pool is disabled so each call dials afresh: otherwise
	// the second call would reuse the mTLS connection opened above and never
	// present a different certificate.
	_, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "no-cert"},
		client.WithDisableConnectionPool(),
		client.WithTLS("", "", "certs/ca.crt", "localhost"),
		client.WithTimeout(800*time.Millisecond))
	if err == nil {
		smoke.Fail("call without a client certificate succeeded; the server requires one")
	}
	fmt.Println("call without a client certificate rejected:", err)

	// The client verifies the server certificate: a different server name
	// does not match the certificate's SANs, so the handshake fails.
	_, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "wrong-name"},
		client.WithDisableConnectionPool(),
		client.WithTLS("certs/client.crt", "certs/client.key", "certs/ca.crt", "wrong.example"),
		client.WithTimeout(800*time.Millisecond))
	if err == nil {
		smoke.Fail("call with the wrong server name succeeded; the certificate does not cover it")
	}
	fmt.Println("call with the wrong server name rejected:", err)

	// mTLS still works after the failures: both directions verified.
	if rsp, err = proxy.Greet(ctx, &greet.GreetRequest{Name: "again"}); err != nil {
		smoke.Fail("call after rejected handshakes: %v", err)
	}
	fmt.Println("mutual TLS still serving:", rsp.Greeting)
}

// init sets the working directory of the application to the directory where
// this source file resides, so the relative certificate paths in trpc_go.yaml
// resolve the same however the binary is launched.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
}
