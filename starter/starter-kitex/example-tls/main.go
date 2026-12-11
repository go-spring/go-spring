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

// Command example-tls serves a standard thrift Kitex service over TLS. The
// TLS side lives entirely in the Driver: the server wraps its listener with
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
	"path/filepath"
	"runtime"
	"time"

	"github.com/cloudwego/gopkg/bufiox"
	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/remote"
	"github.com/cloudwego/kitex/pkg/remote/trans/gonet"
	"github.com/cloudwego/kitex/server"
	"go-spring.org/spring/gs"
	StarterKitex "go-spring.org/starter-kitex"
	echo "go-spring.org/starter-kitex/example-tls/kitex_gen/echo"
	"go-spring.org/starter-kitex/example-tls/kitex_gen/echo/echoservice"
)

// addr is the fixed listen address; the self-test runs in the same process
// and connects to it.
const addr = "127.0.0.1:8891"

func init() {
	gs.Provide(func() StarterKitex.Driver { return tlsDriver{} }).Name("kitexTLSDriver").Caller(1)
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

// tlsDriver is the REPLACE shape. TLS needs a listener the driver owns, so the
// driver creates it, wraps it in tls.NewListener and tells Kitex to use the
// gonet transport: the default netpoll transport converts the listener with
// netpoll.ConvertListener, which does not carry a TLS listener's handshake.
type tlsDriver struct{}

// CreateServer builds the "tls" instance.
func (tlsDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	cert, err := tls.LoadX509KeyPair(filepath.Join(certDir, "server.crt"), filepath.Join(certDir, "server.key"))
	if err != nil {
		return nil, fmt.Errorf("load server certificate: %w", err)
	}
	ln, err := net.Listen("tcp", c.Addr)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", c.Addr, err)
	}
	opts, err := c.ServerOptions()
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	opts = append(opts,
		server.WithTransServerFactory(gonet.NewTransServerFactory()),
		server.WithTransHandlerFactory(gonet.NewSvrTransHandlerFactory()),
		server.WithListener(tls.NewListener(ln, &tls.Config{
			Certificates: []tls.Certificate{cert},
		})),
	)
	svr := server.NewServer(opts...)
	if err := echoservice.RegisterService(svr, &EchoServiceImpl{}); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return StarterKitex.NewServer(c, svr), nil
}

func main() {
	if err := writeCerts(); err != nil {
		fail("write certificates: %v", err)
	}
	gs.RunSmoke(runTest, "The TLS server listens on "+addr+"; follow the README commands in another terminal.")
}

// runTest asserts the TLS round trip and the plaintext client's rejection.
func runTest() {
	ctx := context.Background()

	// The client trusts the generated CA and verifies the server certificate
	// against "localhost", which is one of its SANs.
	caPEM, err := os.ReadFile(filepath.Join(certDir, "ca.crt"))
	if err != nil {
		fail("read CA: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		fail("append CA: no certificate parsed")
	}
	cli, err := echoservice.NewClient("echo-tls",
		client.WithHostPorts(addr),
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
		fail("create TLS client: %v", err)
	}

	// The server serves once the container is ready.
	var rsp *echo.EchoResponse
	deadline := time.Now().Add(5 * time.Second)
	for {
		if rsp, err = cli.Echo(ctx, &echo.EchoRequest{Message: "Go-Spring"}); err == nil {
			break
		} else if time.Now().After(deadline) {
			fail("TLS call: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if want := "Hello, Go-Spring"; rsp.Message != want {
		fail("TLS echo: got %q want %q", rsp.Message, want)
	}
	fmt.Println("TLS echo succeeded:", rsp.Message)

	// A plaintext client speaks thrift to a TLS listener: the server's
	// handshake cannot parse the request, so the call must fail. The timeouts
	// bound the case where the connection stalls instead of being reset.
	plain, err := echoservice.NewClient("echo-plain",
		client.WithHostPorts(addr),
		client.WithConnectTimeout(500*time.Millisecond),
		client.WithRPCTimeout(time.Second),
	)
	if err != nil {
		fail("create plaintext client: %v", err)
	}
	_, plainErr := plain.Echo(ctx, &echo.EchoRequest{Message: "plaintext"})
	if plainErr == nil {
		fail("plaintext client succeeded; the server is supposed to require TLS")
	}
	fmt.Println("plaintext client rejected:", plainErr)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// init sets the working directory of the application to the directory where
// this source file resides, so the relative certificate paths resolve the same
// however the binary is launched.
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
