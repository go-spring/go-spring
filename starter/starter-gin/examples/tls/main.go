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
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGin "go-spring.org/starter-gin"
)

// addr is the configured server entry's address; the smoke client dials it
// directly.
const addr = "127.0.0.1:18443"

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
	// Before smoke.Main starts the application, so the server bean construction
	// finds the files conf/app.properties names.
	if err := writeCerts(); err != nil {
		smoke.Fail("write certificates: %v", err)
	}
	smoke.Main(func() {
		runTest()
	}, "curl --cacert certs/ca.crt --cert certs/client.crt --key certs/client.key https://127.0.0.1:18443/ping")
}

func runTest() {
	pool := readPool()

	// (a) Mutual TLS: the client presents the client pair and verifies the
	// server against the CA. The server serves once the container is ready,
	// so retry until it answers, bounded to 5s.
	pair, err := tls.LoadX509KeyPair(clientCert, clientKey)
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
	for start := time.Now(); ; {
		var err error
		body, err = get(withCert, "https://"+addr+"/ping")
		if err == nil {
			break
		}
		if time.Since(start) > 5*time.Second {
			smoke.Fail("call over mutual TLS: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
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
	if _, err := get(noCert, "https://"+addr+"/ping"); err == nil {
		smoke.Fail("call without a client certificate succeeded; the server requires one")
	} else {
		fmt.Println("call without a client certificate rejected:", err)
	}

	// (c) The listener speaks TLS only: a plaintext HTTP request is answered
	// by the TLS layer itself with 400 and never reaches a handler.
	plain := &http.Client{Timeout: 5 * time.Second}
	if _, err := get(plain, "http://"+addr+"/ping"); err == nil {
		smoke.Fail("plaintext HTTP call succeeded; the server serves TLS only")
	} else {
		fmt.Println("plaintext HTTP call rejected:", err)
	}

	// The marker check.sh greps: a green exit alone would also cover a process
	// that shut down before the assertions ran.
	fmt.Println("SMOKE OK")
}

// readPool returns the CA the generated certificates chain to; the clients
// trust the server through it instead of the host's root set.
func readPool() *x509.CertPool {
	caPEM, err := os.ReadFile(caFile)
	if err != nil {
		smoke.Fail("read CA: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		smoke.Fail("no certificate in %s", caFile)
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
