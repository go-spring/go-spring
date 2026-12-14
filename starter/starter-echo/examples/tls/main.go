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
// spring.echo.tls.tls block — and the RegisterFunc holds no TLS code at all.
//
// The app self-asserts against the running server and exits non-zero on
// failure.
package main

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"go-spring.org/spring/gs"
	StarterEcho "go-spring.org/starter-echo"
)

// The generated certificate paths, relative to this example's directory, as
// named by conf/app.properties.
const (
	caFile     = "certs/ca.crt"
	serverCert = "certs/server.crt"
	serverKey  = "certs/server.key"
	clientCert = "certs/client.crt"
	clientKey  = "certs/client.key"
)

// addr is the configured server entry's address; the smoke client dials it
// directly.
const addr = "127.0.0.1:18444"

func init() {
	// The starter owns TLS: this RegisterFunc mounts routes only.
	gs.Provide(func() StarterEcho.RegisterFunc {
		return func(_ string, s *StarterEcho.Server) error {
			s.Echo().GET("/ping", func(c echo.Context) error { return c.String(http.StatusOK, "pong") })
			return nil
		}
	}).Caller(1)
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
// first's connection. A third client then speaks plain HTTP to the same port;
// the route must not answer it.
func runTest() {
	pool := x509.NewCertPool()
	caPEM, err := os.ReadFile(caFile)
	if err != nil {
		fail("read CA: %v", err)
	}
	if !pool.AppendCertsFromPEM(caPEM) {
		fail("no certificate found in %s", caFile)
	}
	pair, err := tls.LoadX509KeyPair(clientCert, clientKey)
	if err != nil {
		fail("load client pair: %v", err)
	}

	// (a) Mutual TLS: the client verifies the server against the CA and
	// presents the client certificate the server's ca-file requires.
	withCert := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1", Certificates: []tls.Certificate{pair}},
		},
		Timeout: 5 * time.Second,
	}
	var resp *http.Response
	var body []byte
	start := time.Now()
	for {
		resp, body, err = get(withCert, "https://"+addr+"/ping")
		if err == nil {
			break
		}
		// The server binds its listener before it serves; retry until it
		// does, bounded, so a slow start is not mistaken for a TLS failure.
		if time.Since(start) > 10*time.Second {
			fail("mutual TLS request: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if resp.StatusCode != http.StatusOK {
		fail("mutual TLS: got status %d, want 200", resp.StatusCode)
	}
	assertBody(body, "pong")
	fmt.Println("mutual TLS:", strings.TrimSpace(string(body)))

	// (b) No client certificate: the server requires one, so the handshake
	// fails before any response exists.
	noCert := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1"}},
		Timeout:   5 * time.Second,
	}
	if _, _, err = get(noCert, "https://"+addr+"/ping"); err == nil {
		fail("without a client certificate: got a response, want the handshake rejected")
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
	resp, body, err = get(plain, "http://"+addr+"/ping")
	if err != nil {
		fail("plain HTTP: transport error %v, want the server's own 400", err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		fail("plain HTTP: got status %d, want 400 (request must not reach the route)", resp.StatusCode)
	}
	if strings.Contains(string(body), "pong") {
		fail("plain HTTP: the route answered over plaintext: %q", body)
	}
	fmt.Printf("plain HTTP: not served -> %d %s\n", resp.StatusCode, strings.TrimSpace(string(body)))

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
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

func assertBody(got []byte, want string) {
	if strings.TrimSpace(string(got)) != want {
		fail("unexpected body: got %s want %s", got, want)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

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
