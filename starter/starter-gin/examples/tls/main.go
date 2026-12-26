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

// Command example serves one gin server over mutual TLS. TLS is pure
// configuration — the spring.gin.tls.tls block of the server's entry — so the
// Server mounts plain routes and knows nothing about it: cert-file and
// key-file are the server pair, and ca-file makes the server require and
// verify client certificates.
//
// The certificates are generated at startup (certs.go), so nothing secret is
// committed and nothing expires. The app self-asserts against the running
// server and exits non-zero on failure.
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

	"github.com/gin-gonic/gin"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/certs"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
)

func init() {
	// The starter mounts nothing: this Server mounts the example's one
	// route; the bean carries the entry's name, spring.gin.tls. There is no TLS code here — the listener, and the TLS config it
	// serves with, belong to the starter.
	gs.Provide(func() StarterGin.Server { return tlsServer{} }).Name("tls")
}

// tlsServer mounts this example's routes on a server built by NewInstance.
type tlsServer struct{}

func (tlsServer) Build(ctx context.Context, name string, config StarterGin.Config, runtime *inbound.Runtime) (*StarterGin.Instance, error) {
	s, err := StarterGin.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Engine.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong") })
	return s, nil
}

func main() {
	// Before smoke.Run starts the application, so the server bean construction
	// finds the files conf/app.properties names.
	files, err := certs.Write("certs", certs.Options{})
	if err != nil {
		smoke.Fail("write certificates: %v", err)
	}
	// Registered so the self-test can be handed the generated files.
	gs.Provide(func() *certs.Files { return &files }).Name("certFiles")
	smoke.Run(runTest, "curl --cacert certs/ca.crt --cert certs/client.crt --key certs/client.key https://127.0.0.1:18443/ping")
}

// runTest is given the address spring.gin.tls listens on and the generated
// certificate files.
func runTest(ctx context.Context, ts *struct {
	Addr  string       `value:"${spring.gin.tls.addr}"`
	Files *certs.Files `autowire:"certFiles"`
}) {
	pool := readPool(*ts.Files)

	// (a) Mutual TLS: the client presents the client pair and verifies the
	// server against the CA. The server serves once the container is ready,
	// so retry until it answers, bounded to 5s.
	pair, err := tls.LoadX509KeyPair(ts.Files.ClientCert, ts.Files.ClientKey)
	if err != nil {
		smoke.Fail("load client pair: %v", err)
	}
	withCert := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, Certificates: []tls.Certificate{pair}},
		},
		Timeout: 5 * time.Second,
	}
	var body string
	smoke.Retry(func() error {
		var err error
		body, err = get(withCert, "https://"+ts.Addr+"/ping")
		return err
	}, 5*time.Second, "call over mutual TLS")
	if want := "pong"; body != want {
		smoke.Fail("mutual TLS reply: got %q want %q", body, want)
	}
	fmt.Println("mutual TLS call succeeded:", body)

	// (b) Without a client certificate the server rejects the handshake: its
	// ca-file requires one. One attempt, on a client of its own, so the
	// failure is the handshake and not a reused connection.
	noCert := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
		Timeout:   5 * time.Second,
	}
	if _, err := get(noCert, "https://"+ts.Addr+"/ping"); err == nil {
		smoke.Fail("call without a client certificate succeeded; the server requires one")
	} else {
		fmt.Println("call without a client certificate rejected:", err)
	}

	// (c) The listener speaks TLS only: a plaintext HTTP request is answered
	// by the TLS layer itself with 400 and never reaches a handler.
	plain := &http.Client{Timeout: 5 * time.Second}
	if _, err := get(plain, "http://"+ts.Addr+"/ping"); err == nil {
		smoke.Fail("plaintext HTTP call succeeded; the server serves TLS only")
	} else {
		fmt.Println("plaintext HTTP call rejected:", err)
	}
}

// readPool returns the CA the generated certificates chain to; the clients
// trust the server through it instead of the host's root set.
func readPool(files certs.Files) *x509.CertPool {
	caPEM, err := os.ReadFile(files.CA)
	if err != nil {
		smoke.Fail("read CA: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		smoke.Fail("no certificate in %s", files.CA)
	}
	return pool
}

// get performs the request on client and returns the trimmed body; it fails
// unless the response is 200.
func get(client *http.Client, url string) (string, error) {
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d for %s", resp.StatusCode, url)
	}
	return strings.TrimSpace(string(body)), nil
}
