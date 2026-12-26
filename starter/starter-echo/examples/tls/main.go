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

// Command example serves one Echo server over mutual TLS. The certificates
// are generated at startup (certs.go), so nothing secret is committed and
// nothing expires. TLS is plain starter configuration — the instance's
// spring.echo.tls.tls block — and the Server bean holds no TLS code at all.
//
// The app self-asserts against the running server and exits non-zero on
// failure.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/certs"
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
)

func init() {
	// The starter owns TLS: this bean mounts routes only.
	gs.Provide(func() StarterEcho.Server { return tlsServer{} }).Name("tls")
}

// tlsServer mounts this example's routes on a server built by NewInstance.
type tlsServer struct{}

func (tlsServer) Build(ctx context.Context, name string, config StarterEcho.Config, runtime *inbound.Runtime) (*StarterEcho.Instance, error) {
	s, err := StarterEcho.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Echo.GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
	return s, nil
}

func main() {
	files, err := certs.Write("certs", certs.Options{})
	if err != nil {
		smoke.Fail("write certificates: %v", err)
	}
	// Registered so the self-test can be handed the generated files.
	gs.Provide(func() *certs.Files { return &files }).Name("certFiles")
	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest asserts both directions of mutual TLS. The first client presents the
// client pair and verifies the server against the CA; the second keeps the CA
// but presents no client certificate, so the server rejects it in the
// handshake. The two clients are separate, so the second never reuses the
// first's connection. A third client then speaks plain HTTP to the same port;
// the route must not answer it.
//
// It is given the address spring.echo.tls listens on and the generated
// certificate files.
func runTest(ctx context.Context, ts *struct {
	Addr  string       `value:"${spring.echo.tls.addr}"`
	Files *certs.Files `autowire:"certFiles"`
}) {
	files := *ts.Files
	pool := x509.NewCertPool()
	caPEM, err := os.ReadFile(files.CA)
	if err != nil {
		smoke.Fail("read CA: %v", err)
	}
	if !pool.AppendCertsFromPEM(caPEM) {
		smoke.Fail("no certificate found in %s", files.CA)
	}
	pair, err := tls.LoadX509KeyPair(files.ClientCert, files.ClientKey)
	if err != nil {
		smoke.Fail("load client pair: %v", err)
	}

	// (a) Mutual TLS: the client verifies the server against the CA and
	// presents the client certificate the server's ca-file requires.
	withCert := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1", Certificates: []tls.Certificate{pair}},
		},
		Timeout: 5 * time.Second,
	}
	// The server binds its listener before it serves; retry until it does,
	// bounded, so a slow start is not mistaken for a TLS failure.
	var resp *http.Response
	var body []byte
	smoke.Retry(func() error {
		var err error
		resp, body, err = get(withCert, "https://"+ts.Addr+"/ping")
		return err
	}, 10*time.Second, "mutual TLS request")
	if resp.StatusCode != http.StatusOK {
		smoke.Fail("mutual TLS: got status %d, want 200", resp.StatusCode)
	}
	if got := strings.TrimSpace(string(body)); got != "pong" {
		smoke.Fail("mutual TLS: got %q, want %q", got, "pong")
	}
	fmt.Println("mutual TLS:", strings.TrimSpace(string(body)))

	// (b) No client certificate: the server requires one, so the handshake
	// fails before any response exists.
	noCert := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}},
		Timeout:   5 * time.Second,
	}
	if _, _, err = get(noCert, "https://"+ts.Addr+"/ping"); err == nil {
		smoke.Fail("without a client certificate: got a response, want the handshake rejected")
	}
	fmt.Println("no client certificate: rejected ->", lastLine(err.Error()))

	// (c) Plain HTTP against the TLS port: the request never reaches the
	// application. Go's HTTP server recognizes a plaintext request on a TLS
	// listener and answers it itself with 400, so the route is not served
	// over plaintext. The transport ignores proxy environment variables, so a
	// proxy configured in the developer's shell cannot answer on the server's
	// behalf.
	plain := &http.Client{
		Transport: &http.Transport{Proxy: nil},
		Timeout:   5 * time.Second,
	}
	resp, body, err = get(plain, "http://"+ts.Addr+"/ping")
	if err != nil {
		smoke.Fail("plain HTTP: transport error %v, want the server's own 400", err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		smoke.Fail("plain HTTP: got status %d, want 400 (request must not reach the route)", resp.StatusCode)
	}
	if strings.Contains(string(body), "pong") {
		smoke.Fail("plain HTTP: the route answered over plaintext: %q", body)
	}
	fmt.Printf("plain HTTP: not served -> %d %s\n", resp.StatusCode, strings.TrimSpace(string(body)))

}

// get performs the request with client and returns the response and body; a
// transport failure is returned as err with nil response.
func get(client *http.Client, url string) (*http.Response, []byte, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, nil, err
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, body, nil
}

// lastLine keeps the informative tail of a transport error.
func lastLine(s string) string {
	if i := strings.LastIndexByte(s, ':'); i >= 0 {
		return strings.TrimSpace(s[i+1:])
	}
	return s
}
