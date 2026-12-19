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

// Command tls shows a goframe HTTP server that speaks TLS only, and
// the self-test verifies both directions: a client that trusts the example CA
// talks to it, a client that trusts another CA is rejected in the handshake,
// and a plaintext request to the same port is refused before it reaches a
// handler.
//
// The certificate pair is generated at startup, so the example commits no
// private key and never expires.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.goframe-http.api).
	// Its certificate paths are relative to this directory; the init below
	// chdirs there. The starter has already set the entry's addr; enabling
	// HTTPS makes ghttp move it to the HTTPS listener and drop the plaintext
	// one at Start, so the port serves TLS only.
	gs.Provide(func() StarterGoFrameHTTP.Server { return apiServer{} }).Name("api")
}

// apiServer mounts this example's routes on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(ctx context.Context, name string, config StarterGoFrameHTTP.Config,
	runtime *inbound.Runtime) (*StarterGoFrameHTTP.Instance, error) {
	s, err := StarterGoFrameHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.HTTP.EnableHTTPS("certs/server.crt", "certs/server.key", &tls.Config{MinVersion: tls.VersionTLS12})
	s.HTTP.Group("/", func(group *ghttp.RouterGroup) {
		group.GET("/hello", func(r *ghttp.Request) {
			r.Response.Writeln("Hello over TLS!")
		})
	})
	return s, nil
}

const (
	addr = "127.0.0.1:18443"
	base = "https://" + addr
)

func main() {
	if err := writeCerts(); err != nil {
		smoke.Fail("write certificates: %v", err)
	}
	smoke.Main(func() {
		runTest()
	}, "curl --cacert certs/ca.crt https://127.0.0.1:18443/hello")

	// smoke.Main returns after the container has shut down. The listener must be
	// gone by then, not just the goroutine.
	smoke.AssertPortClosed(addr)
	fmt.Println("TLS listener is closed after shutdown")
	fmt.Println("SMOKE OK")
}

// runTest exercises the three cases the TLS configuration is meant to
// separate: a trusted client succeeds, a plaintext client is refused, and a
// client verifying against the wrong CA fails the handshake. The trusted
// request is repeated at the end, so a failed handshake cannot leave the
// server broken.
func runTest() {
	trusted := newTLSClient("certs/ca.crt")

	status, body := waitForTLS(trusted, base+"/hello")
	assertStatus(status, http.StatusOK)
	assertBody(body, "Hello over TLS!")
	fmt.Println("HTTPS request succeeded:", strings.TrimSpace(body))

	// A plaintext request hits the TLS listener. There is no plaintext
	// listener to fall back to, so the request never reaches the handler: Go's
	// HTTP server answers 400 "Client sent an HTTP request to an HTTPS
	// server", or the connection is dropped.
	status, body, err := plaintextGet("http://" + addr + "/hello")
	if err == nil {
		if status != http.StatusBadRequest {
			smoke.Fail("plaintext request: got status %d, want 400 or a handshake error", status)
		}
		if !strings.Contains(body, "HTTPS server") {
			smoke.Fail("plaintext request: got body %q, want the HTTPS-server rejection", body)
		}
		fmt.Println("plaintext HTTP request refused: status", status, strings.TrimSpace(body))
	} else {
		fmt.Println("plaintext HTTP request refused:", err)
	}

	// The self-test trusts a CA that did not sign the server certificate, so
	// verification fails in the handshake.
	rogue := newTLSClient("certs/rogue-ca.crt")
	_, _, err = get(rogue, base+"/hello")
	if err == nil {
		smoke.Fail("a client trusting the wrong CA completed the request")
	}
	var unknown x509.UnknownAuthorityError
	if !errors.As(err, &unknown) {
		smoke.Fail("wrong-CA client: got %v, want a certificate verification error", err)
	}
	fmt.Println("client trusting the wrong CA rejected:", err)

	// The failures did not affect the server.
	status, body, err = get(trusted, base+"/hello")
	if err != nil {
		smoke.Fail("HTTPS request after rejected handshakes: %v", err)
	}
	assertStatus(status, http.StatusOK)
	assertBody(body, "Hello over TLS!")
	fmt.Println("HTTPS still serving after rejected handshakes")
}

// newTLSClient returns a client that trusts the CA in caFile and verifies the
// server name from the URL. It disables proxy lookup so the example always
// dials the local listener.
func newTLSClient(caFile string) *http.Client {
	caPEM, err := os.ReadFile(caFile)
	if err != nil {
		smoke.Fail("read %s: %v", caFile, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		smoke.Fail("no certificates in %s", caFile)
	}
	return &http.Client{
		Timeout: 3 * time.Second,
		Transport: &http.Transport{
			Proxy:           nil,
			TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		},
	}
}

// waitForTLS retries until the server is listening; the self-test starts
// alongside the container, before the readiness signal opens the listener.
func waitForTLS(client *http.Client, url string) (int, string) {
	deadline := time.Now().Add(8 * time.Second)
	for {
		status, body, err := get(client, url)
		if err == nil {
			return status, body
		}
		if time.Now().After(deadline) {
			smoke.Fail("request %s: %v", url, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// get performs a request and returns status and body. A transport error is
// returned to the caller; a non-2xx status is a case under test.
func get(client *http.Client, url string) (int, string, error) {
	resp, err := client.Get(url)
	if err != nil {
		return 0, "", err
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return 0, "", err
	}
	return resp.StatusCode, string(body), nil
}

// plaintextGet sends an ordinary HTTP request to the TLS port, with no proxy.
func plaintextGet(url string) (int, string, error) {
	client := &http.Client{
		Timeout:   3 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	return get(client, url)
}

func assertStatus(got, want int) {
	if got != want {
		smoke.Fail("unexpected status: got %d want %d", got, want)
	}
}

func assertBody(got string, want string) {
	if strings.TrimSpace(got) != want {
		smoke.Fail("unexpected body: got %s want %s", got, want)
	}
}

// init sets the working directory to the directory where this source file
// resides, so the relative certificate paths resolve however the binary is
// launched.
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
