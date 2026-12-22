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

// Command examples/tls serves one Triple server over mutual TLS. The
// certificates are generated at startup (certs.go), so nothing secret is
// committed and nothing expires.
//
// TLS is not a starter key: conf/dubbogo.yaml carries dubbo-go's native
// tls_config block, which spring.dubbo.global.config-file hands to the
// process-level instance. The client supplies the matching
// client.WithClientTLSOption.
//
// The app self-asserts against the running server and exits non-zero on
// failure.
package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/client"
	"dubbo.apache.org/dubbo-go/v3/tls"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/certs"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/tls/idl/proto"
)

// tlsFiles are the generated certificates, written by certs.Write before the
// application starts; conf/app.properties names the same paths.
var tlsFiles certs.Files

// addr is the configured server entry's address; the smoke client dials it
// directly, so no registry is needed.
const addr = "127.0.0.1:20002"

// The starter's process-level beans, captured when the container wires the
// bean below. smoke.Main starts the check before wiring completes, so the
// accessors wait. Exporting the bean as a Rooter is what makes an otherwise
// uninjected bean get built at all.
var smokeInstance *dubbo.Instance

type clientRef struct{}

func waitInstance() *dubbo.Instance {
	start := time.Now()
	for smokeInstance == nil {
		if time.Since(start) > 30*time.Second {
			smoke.Fail("starter instance bean was never constructed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return smokeInstance
}

func init() {
	// The starter registers no service: the Server bean named after the entry
	// registers the example's. Mutual TLS comes from
	// conf/dubbogo.yaml, so this file contains no instance option at all.
	gs.Provide(func(asm *StarterDubbo.Assembly) StarterDubbo.Server { return &apiServer{asm: asm} }).Name("tls")

	gs.Provide(func(ins *dubbo.Instance) *clientRef {
		smokeInstance = ins
		return &clientRef{}
	}).As[gs.Rooter]()
}

// apiServer registers this example's services on a server built by
// Assembly.NewServer.
type apiServer struct {
	asm *StarterDubbo.Assembly
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, _ *inbound.Runtime) (*StarterDubbo.Instance, error) {
	instance, err := s.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	n := instance.Native
	if err := greet.RegisterGreetServiceHandler(n, &GreetProvider{instance: name}); err != nil {
		return nil, err
	}
	return instance, nil
}

// GreetProvider implements the GreetServiceHandler generated from greet.proto.
type GreetProvider struct {
	// instance is the spring.dubbo.server entry name, so a reply names its server.
	instance string
}

func (p *GreetProvider) Greet(_ context.Context, req *greet.GreetRequest) (*greet.GreetResponse, error) {
	return &greet.GreetResponse{
		Greeting: "Hello over mutual TLS from " + p.instance + ", " + req.Name + "!",
	}, nil
}

func main() {
	var err error
	if tlsFiles, err = certs.Write("certs", certs.Options{DNS: []string{"localhost"}}); err != nil {
		smoke.Fail("write certificates: %v", err)
	}
	smoke.Main(func() {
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
	smoke.Retry(func() error {
		var err error
		rsp, err = svc.Greet(ctx, &greet.GreetRequest{Name: "Go-Spring"})
		return err
	}, 5*time.Second, "call over mutual TLS")
	if want := "Hello over mutual TLS from tls, Go-Spring!"; rsp.Greeting != want {
		smoke.Fail("mutual TLS greeting: got %q want %q", rsp.Greeting, want)
	}
	fmt.Println("mutual TLS call succeeded:", rsp.Greeting)

	// The server requires a client certificate: a client that presents none is
	// rejected in the handshake. One attempt, so the failure is the handshake
	// and not a retry budget.
	// TLS is a client-level option, and this case needs a *different* client
	// TLS config (CA only, no certificate). The starter's client cannot express
	// that, so this derives a second client from the same instance.
	noCert, err := waitInstance().NewClient(
		client.WithClientURL(addr),
		client.WithClientTLSOption(
			tls.WithCACertFile(tlsFiles.CA),
			tls.WithServerName("localhost"),
		),
		client.WithClientRetries(0),
	)
	if err != nil {
		smoke.Fail("create no-certificate client: %v", err)
	}
	noCertSvc, err := greet.NewGreetService(noCert)
	if err != nil {
		smoke.Fail("create no-certificate greet service: %v", err)
	}
	if _, err = noCertSvc.Greet(ctx, &greet.GreetRequest{Name: "no-cert"}); err == nil {
		smoke.Fail("call without a client certificate succeeded; the server requires one")
	} else if errors.Is(err, context.DeadlineExceeded) {
		smoke.Fail("call without a client certificate timed out; want a handshake rejection: %v", err)
	} else {
		fmt.Println("call without a client certificate rejected:", err)
	}

}

// dial returns the greet reference on a client that presents the client pair
// and verifies the server against the CA. Client TLS is a client-level option,
// and the instance's tls_config holds the *server's* identity, so the starter's
// client cannot serve this case; both clients here are derived from the same
// process-level instance.
func dial() greet.GreetService {
	cli, err := waitInstance().NewClient(
		client.WithClientURL(addr),
		client.WithClientTLSOption(
			tls.WithCACertFile(tlsFiles.CA),
			tls.WithCertFile(tlsFiles.ClientCert),
			tls.WithKeyFile(tlsFiles.ClientKey),
			tls.WithServerName("localhost"),
		),
	)
	if err != nil {
		smoke.Fail("create mutual TLS client: %v", err)
	}
	svc, err := greet.NewGreetService(cli)
	if err != nil {
		smoke.Fail("create greet service: %v", err)
	}
	return svc
}
