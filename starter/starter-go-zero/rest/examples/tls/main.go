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

// Command examples/tls is the go-zero/rest TLS example. The certificate paths
// are native RestConf fields, so they live in conf/api.yaml — no starter key
// and no code hook. go-zero's engine switches to HTTPS when either file is set.
// The app writes the certificates before wiring, then self-asserts an HTTPS
// call and a rejected plaintext call, and exits non-zero on failure.
package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"context"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

func init() {
	// The Server bean mounts the example's one route.
	gs.Provide(func() StarterGoZeroREST.Server { return apiServer{} }).Name("go-zero-rest")
}

// apiServer mounts this example's route on a server built by NewInstance.
type apiServer struct{}

func (apiServer) Build(_ context.Context, _ string, config StarterGoZeroREST.Config, _ *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	instance, err := StarterGoZeroREST.NewInstance(config, nil)
	if err != nil {
		return nil, err
	}
	instance.REST.AddRoute(rest.Route{
		Method: http.MethodGet,
		Path:   "/greet",
		Handler: func(w http.ResponseWriter, r *http.Request) {
			httpx.OkJson(w, map[string]string{
				"message": "Hi, " + r.URL.Query().Get("name"),
			})
		},
	})
	return instance, nil
}

func main() {
	files, err := generateTLSFiles()
	if err != nil {
		smoke.Fail("generate certificates: %v", err)
	}
	tlsCertFiles = files
	fmt.Println("certificates written to certs/")

	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
		fmt.Println("SMOKE OK")
	}, "curl --cacert <ca.crt> 'https://127.0.0.1:8888/greet?name=world'")
}

// runTest asserts the two sides of the TLS switch: a client that trusts the
// generated CA succeeds over HTTPS, and a plaintext client is rejected by the
// HTTPS listener.
func runTest() {
	pool := x509.NewCertPool()
	caPEM, err := os.ReadFile(tlsCertFiles.caCert)
	if err != nil {
		smoke.Fail("read CA: %v", err)
	}
	if !pool.AppendCertsFromPEM(caPEM) {
		smoke.Fail("append CA: no certificate parsed")
	}
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		},
		Timeout: 5 * time.Second,
	}

	body := getJSON(client, "https://127.0.0.1:8888/greet?name=world", http.StatusOK)
	fmt.Println("Response over HTTPS:", body)
	if body["message"] != "Hi, world" {
		smoke.Fail("unexpected HTTPS greeting: got %q", body["message"])
	}

	// Plain HTTP to a TLS listener never reaches the route: net/http answers
	// with a 400 and says the server expects HTTPS. Either a transport error
	// or a non-200 status counts as rejection; a 200 would mean TLS was off.
	resp, err := client.Get("http://127.0.0.1:8888/greet?name=world")
	if err != nil {
		fmt.Println("plaintext request rejected:", err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	plain, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusOK {
		smoke.Fail("plaintext request to the TLS listener succeeded with 200: %s", plain)
	}
	fmt.Printf("plaintext request rejected: HTTP %d (%s)\n", resp.StatusCode, strings.TrimSpace(string(plain)))
}

// getJSON performs one request and asserts both the status and the JSON
// object shape; fail exits non-zero.
func getJSON(client *http.Client, url string, wantStatus int) map[string]any {
	resp, err := client.Get(url)
	if err != nil {
		smoke.Fail("request %s: %v", url, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != wantStatus {
		smoke.Fail("request %s: got status %d want %d (%s)", url, resp.StatusCode, wantStatus, body)
	}
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		smoke.Fail("request %s: invalid JSON %q: %v", url, body, err)
	}
	return v
}

// init sets the working directory of the application to the directory where
// this source file resides, so conf/app.properties resolves the same however
// the binary is launched.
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
