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

// Command examples/tls serves a standard thrift Kitex service over TLS. The
// TLS side lives entirely in the Server bean: it wraps a listener with
// tls.NewListener and switches to the gonet transport, and the client supplies
// a TLS-dialing remote.Dialer with the same transport. No starter key and no
// new dependency is involved; the certificates are generated at startup.
//
// The app self-asserts a TLS round trip, then asserts that a plaintext client
// cannot complete the handshake, and exits non-zero on failure.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/cloudwego/gopkg/bufiox"
	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/remote"
	"github.com/cloudwego/kitex/pkg/remote/trans/gonet"
	"github.com/cloudwego/kitex/server"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/certs"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/examples/tls/kitex_gen/echo"
	"go-spring.org/starter-kitex/examples/tls/kitex_gen/echo/echoservice"
)

func init() {
	gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")
}

// apiServer registers this example's services on a server built by NewInstance.
type apiServer struct{}

// Build owns the TLS listener: it loads the server pair, listens on the
// configured address, wraps the listener with tls.NewListener and switches to
// the gonet transport, which accepts from a tls.Listener directly. Then it
// registers the service.
func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, _ *inbound.Runtime) (*StarterKitex.Instance, error) {
	// The pair main wrote to certs/ before smoke.Run started the application.
	cert, err := tls.LoadX509KeyPair("certs/server.crt", "certs/server.key")
	if err != nil {
		return nil, fmt.Errorf("load server certificate: %w", err)
	}
	ln, err := net.Listen("tcp", config.Addr)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", config.Addr, err)
	}
	instance, err := StarterKitex.NewInstance(config,
		server.WithTransServerFactory(gonet.NewTransServerFactory()),
		server.WithTransHandlerFactory(gonet.NewSvrTransHandlerFactory()),
		server.WithListener(tls.NewListener(ln, &tls.Config{
			Certificates: []tls.Certificate{cert},
		})),
	)
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}

// EchoServiceImpl implements the thrift-generated EchoService.
type EchoServiceImpl struct{}

// Echo returns a greeting for the request message.
func (s *EchoServiceImpl) Echo(ctx context.Context, req *echo.EchoRequest) (*echo.EchoResponse, error) {
	return &echo.EchoResponse{Message: "Hello, " + req.Message}, nil
}

// tlsConn gives the gonet transport the buffered reader/writer its extension
// expects. gonet's own dialer wraps a net.Conn this way, but that wrapper is
// unexported and a TLS dialer has to hand back the tls.Conn it created.
type tlsConn struct {
	*tls.Conn
	r *bufiox.DefaultReader
	w *bufiox.DefaultWriter
}

func newTLSConn(conn *tls.Conn) *tlsConn {
	return &tlsConn{
		Conn: conn,
		r:    bufiox.NewDefaultReader(conn),
		w:    bufiox.NewDefaultWriter(conn),
	}
}

// Reader implements the reader side gonet's transport extension asserts for.
func (c *tlsConn) Reader() *bufiox.DefaultReader { return c.r }

// Writer implements the writer side gonet's transport extension asserts for.
func (c *tlsConn) Writer() *bufiox.DefaultWriter { return c.w }

func main() {
	files, err := certs.Write("certs", certs.Options{DNS: []string{"localhost"}})
	if err != nil {
		smoke.Fail("write certificates: %v", err)
	}
	// Registered so the self-test can be handed the generated files.
	gs.Provide(func() *certs.Files { return &files }).Name("certFiles")
	smoke.Run(runTest, "The TLS server listens on 127.0.0.1:8891; follow the README commands in another terminal.")
}

// runTest asserts the TLS round trip and the plaintext client's rejection.
//
// It is given the address spring.kitex listens on and the generated
// certificate files.
func runTest(ctx context.Context, ts *struct {
	Addr  string       `value:"${spring.kitex.addr}"`
	Files *certs.Files `autowire:"certFiles"`
}) {

	// The client trusts the generated CA and verifies the server certificate
	// against "localhost", which is one of its SANs.
	caPEM, err := os.ReadFile(ts.Files.CA)
	if err != nil {
		smoke.Fail("read CA: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		smoke.Fail("append CA: no certificate parsed")
	}
	cli, err := echoservice.NewClient("echo-tls",
		client.WithHostPorts(ts.Addr),
		client.WithTransHandlerFactory(gonet.NewCliTransHandlerFactory()),
		client.WithDialer(remote.SynthesizedDialer{
			DialFunc: func(network, address string, timeout time.Duration) (net.Conn, error) {
				conn, err := tls.DialWithDialer(&net.Dialer{Timeout: timeout}, network, address, &tls.Config{
					RootCAs:    pool,
					ServerName: "localhost",
				})
				if err != nil {
					return nil, err
				}
				return newTLSConn(conn), nil
			},
		}),
	)
	if err != nil {
		smoke.Fail("create TLS client: %v", err)
	}

	// The server serves once the container is ready.
	var rsp *echo.EchoResponse
	smoke.Retry(func() error {
		var err error
		rsp, err = cli.Echo(ctx, &echo.EchoRequest{Message: "Go-Spring"})
		return err
	}, 5*time.Second, "TLS call")
	if want := "Hello, Go-Spring"; rsp.Message != want {
		smoke.Fail("TLS echo: got %q want %q", rsp.Message, want)
	}
	fmt.Println("TLS echo succeeded:", rsp.Message)

	// A plaintext client speaks thrift to a TLS listener: the server's
	// handshake cannot parse the request, so the call must fail. The timeouts
	// bound the case where the connection stalls instead of being reset.
	plain, err := echoservice.NewClient("echo-plain",
		client.WithHostPorts(ts.Addr),
		client.WithConnectTimeout(500*time.Millisecond),
		client.WithRPCTimeout(time.Second),
	)
	if err != nil {
		smoke.Fail("create plaintext client: %v", err)
	}
	_, plainErr := plain.Echo(ctx, &echo.EchoRequest{Message: "plaintext"})
	if plainErr == nil {
		smoke.Fail("plaintext client succeeded; the server is supposed to require TLS")
	}
	fmt.Println("plaintext client rejected:", plainErr)
}
