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

// Command example-tls serves one Triple instance over mutual TLS. The
// certificates are generated at startup (certs.go), so nothing secret is
// committed and nothing expires.
//
// TLS is not a starter key: the starter's Config only names the address and
// the protocol, so the Driver supplies dubbo.WithTLS when it builds the
// instance — the REPLACE shape. The client supplies the matching
// client.WithClientTLSOption.
//
// The app self-asserts against the running server and exits non-zero on
// failure.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/tls"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/example-tls/idl/proto"
)

// The generated certificate paths, relative to this example's directory.
const (
	caFile     = "certs/ca.crt"
	serverCert = "certs/server.crt"
	serverKey  = "certs/server.key"
	clientCert = "certs/client.crt"
	clientKey  = "certs/client.key"
)

// addr is the configured entry's address; the smoke client dials it directly,
// so no registry is needed.
const addr = "127.0.0.1:20002"

func init() {
	// A custom Driver bean coexists with the bundled DefaultDriver, so the
	// configured instance names the one it uses in its ${driver} key.
	gs.Provide(func() StarterDubbo.Driver {
		return tlsDriver{}
	}).Name("dubboTLSDriver").Caller(1)
}

// tlsDriver is the REPLACE shape: it builds the instance from
// Config.InstanceOptions plus the native dubbo.WithTLS option, then registers
// the service on the server it produced. The server's CA turns on mutual TLS:
// a client certificate signed by that CA is required.
type tlsDriver struct{}

func (tlsDriver) CreateServer(_ context.Context, name string, c StarterDubbo.Config) (*StarterDubbo.Server, error) {
	opts, err := c.InstanceOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts, dubbo.WithTLS(
		tls.WithCACertFile(caFile),
		tls.WithCertFile(serverCert),
		tls.WithKeyFile(serverKey),
		tls.WithServerName("localhost"),
	))
	ins, err := dubbo.NewInstance(opts...)
	if err != nil {
		return nil, err
	}
	svr, err := ins.NewServer()
	if err != nil {
		return nil, err
	}
	if err := greet.RegisterGreetServiceHandler(svr, &GreetProvider{instance: name}); err != nil {
		return nil, err
	}
	return StarterDubbo.NewServer(c, svr), nil
}

// GreetProvider implements the GreetServiceHandler generated from greet.proto.
type GreetProvider struct {
	// instance is the spring.dubbo entry name, so a reply names its server.
	instance string
}

func (p *GreetProvider) Greet(_ context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	return &greet.GreetResponse{
		Greeting: "Hello over mutual TLS from " + p.instance + ", " + req.Name + "!",
	}, nil
}

func main() {
	if err := writeCerts(); err != nil {
		fail("write certificates: %v", err)
	}
	gs.RunSmoke(func() {
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest asserts both directions of mutual TLS. The first client presents the
// client pair and verifies the server against the CA; the second keeps the CA
// but presents no client certificate, so the server rejects it in the
// handshake. The two clients are separate, so the second never reuses the
// first one's already-verified connection.
func runTest() {
	ctx := context.Background()
	svc := dial()

	// The server serves once the container is ready; retry until it answers,
	// bounded to 5s.
	var rsp *greet.GreetResponse
	var err error
	for start := time.Now(); ; {
		rsp, err = svc.Greet(ctx, &greet.GreetRequest{Name: "Go-Spring"})
		if err == nil {
			break
		}
		if time.Since(start) > 5*time.Second {
			fail("call over mutual TLS: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if want := "Hello over mutual TLS from tls, Go-Spring!"; rsp.Greeting != want {
		fail("mutual TLS greeting: got %q want %q", rsp.Greeting, want)
	}
	fmt.Println("mutual TLS call succeeded:", rsp.Greeting)

	// The server requires a client certificate: a client that presents none is
	// rejected in the handshake. One attempt, so the failure is the handshake
	// and not a retry budget.
	noCert, err := client.NewClient(
		client.WithClientURL(addr),
		client.WithClientTLSOption(
			tls.WithCACertFile(caFile),
			tls.WithServerName("localhost"),
		),
		client.WithClientRetries(0),
	)
	if err != nil {
		fail("create no-certificate client: %v", err)
	}
	noCertSvc, err := greet.NewGreetService(noCert)
	if err != nil {
		fail("create no-certificate greet service: %v", err)
	}
	if _, err = noCertSvc.Greet(ctx, &greet.GreetRequest{Name: "no-cert"}); err == nil {
		fail("call without a client certificate succeeded; the server requires one")
	} else if errors.Is(err, context.DeadlineExceeded) {
		fail("call without a client certificate timed out; want a handshake rejection: %v", err)
	} else {
		fmt.Println("call without a client certificate rejected:", err)
	}

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// dial creates a direct client for addr that presents the client pair and
// verifies the server against the CA, and returns the greet service on it.
func dial() greet.GreetService {
	cli, err := client.NewClient(
		client.WithClientURL(addr),
		client.WithClientTLSOption(
			tls.WithCACertFile(caFile),
			tls.WithCertFile(clientCert),
			tls.WithKeyFile(clientKey),
			tls.WithServerName("localhost"),
		),
	)
	if err != nil {
		fail("create mutual TLS client: %v", err)
	}
	svc, err := greet.NewGreetService(cli)
	if err != nil {
		fail("create greet service: %v", err)
	}
	return svc
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory of the application to the directory where
// this source file resides, so the relative certificate paths resolve the
// same however the binary is launched.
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
