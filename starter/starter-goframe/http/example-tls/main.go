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

// Command example-tls shows a goframe HTTP server that speaks TLS only, and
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
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	// The only Driver bean, so the entry may select it by name. Its certificate
	// paths are relative to this directory; the init below chdirs there.
	gs.Provide(func() StarterGoFrameHTTP.Driver {
		return tlsDriver{certFile: "certs/server.crt", keyFile: "certs/server.key"}
	}).Name("tlsDriver")
}

// tlsDriver REPLACEs the standard assembly: the entry's addr becomes the HTTPS
// listening address, and there is no plaintext listener at all.
type tlsDriver struct {
	certFile string
	keyFile  string
}

func (d tlsDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	svr := g.Server(c.Name)

	// These three calls are the whole TLS configuration:
	//
	//   - SetHTTPSAddr names the HTTPS listener.
	//   - SetAddr("") removes the default plaintext listener (ghttp starts on
	//     ":0" unless told otherwise), so the port serves TLS only.
	//   - EnableHTTPS loads the pair. It returns nothing and exits the process
	//     when a file is missing, which is why main writes the certificates
	//     before the container starts.
	//   - SetTLSConfig customizes the handshake; the certificate pair set by
	//     EnableHTTPS is kept.
	svr.SetHTTPSAddr(c.Addr)
	svr.SetAddr("")
	svr.EnableHTTPS(d.certFile, d.keyFile)
	svr.SetTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12})

	svr.Group("/", func(group *ghttp.RouterGroup) {
		group.GET("/hello", func(r *ghttp.Request) {
			r.Response.Writeln("Hello over TLS!")
		})
	})
	return StarterGoFrameHTTP.NewServer(svr), nil
}

const (
	addr = "127.0.0.1:8443"
	base = "https://" + addr
)

func main() {
	if err := writeCerts(); err != nil {
		fail("write certificates: %v", err)
	}
	gs.RunSmoke(func() {
		runTest()
	}, "curl --cacert certs/ca.crt https://127.0.0.1:8443/hello")

	// RunSmoke returns after the container has shut down. The listener must be
	// gone by then, not just the goroutine.
	assertPortClosed(addr)
	fmt.Println("TLS listener is closed after shutdown")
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
			fail("plaintext request: got status %d, want 400 or a handshake error", status)
		}
		if !strings.Contains(body, "HTTPS server") {
			fail("plaintext request: got body %q, want the HTTPS-server rejection", body)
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
		fail("a client trusting the wrong CA completed the request")
	}
	var unknown x509.UnknownAuthorityError
	if !errors.As(err, &unknown) {
		fail("wrong-CA client: got %v, want a certificate verification error", err)
	}
	fmt.Println("client trusting the wrong CA rejected:", err)

	// The failures did not affect the server.
	status, body, err = get(trusted, base+"/hello")
	if err != nil {
		fail("HTTPS request after rejected handshakes: %v", err)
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
		fail("read %s: %v", caFile, err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		fail("no certificates in %s", caFile)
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
			fail("request %s: %v", url, err)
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
		fail("unexpected status: got %d want %d", got, want)
	}
}

func assertBody(got string, want string) {
	if strings.TrimSpace(got) != want {
		fail("unexpected body: got %s want %s", got, want)
	}
}

// assertPortClosed fails unless dialing addr is refused.
func assertPortClosed(addr string) {
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err == nil {
		_ = conn.Close()
		fail("%s still accepts connections after shutdown", addr)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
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
