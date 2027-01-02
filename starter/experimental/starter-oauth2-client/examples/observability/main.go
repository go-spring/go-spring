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

// Package main is starter-oauth2-client's observability example: an OAuth2
// client call exports a client span to stdout and writes an access log, and
// starter-actuator + starter-otel expose health probes and runtime metrics
// with no application-side instrumentation.
package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"

	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterOAuth2Client "go-spring.org/starter-oauth2-client"
	"go-spring.org/stdlib/goutil"
	"golang.org/x/oauth2"
)

// issuedToken is the access token the stand-in authorization server hands out
// and the resource server expects to see on protected requests.
const issuedToken = "demo-access-token"

// Service consumes the "downstream" registration defined under
// conf/app.properties.
type Service struct {
	Downstream *StarterOAuth2Client.Client `autowire:"downstream"`
	Tokens     oauth2.TokenSource          `autowire:"downstream"`
}

// startAuthServer runs a minimal OIDC-discoverable authorization server on
// :9411.
func startAuthServer() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"issuer":"http://127.0.0.1:9411","authorization_endpoint":"http://127.0.0.1:9411/oauth/authorize","token_endpoint":"http://127.0.0.1:9411/oauth/token"}`))
	})
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if r.PostForm.Get("grant_type") != "client_credentials" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"unsupported_grant_type"}`))
			return
		}
		_, _ = fmt.Fprintf(w, `{"access_token":%q,"token_type":"Bearer","expires_in":3600}`, issuedToken)
	})
	ln, err := net.Listen("tcp", "127.0.0.1:9411")
	if err != nil {
		return err
	}
	goutil.Go(log.RootFields(), func(ctx context.Context) { _ = http.Serve(ln, mux) }, goutil.InheritCancel)
	return nil
}

// startResourceServer runs a protected downstream API on :9412.
func startResourceServer() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/hello", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+issuedToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("hello from protected resource"))
	})
	ln, err := net.Listen("tcp", "127.0.0.1:9412")
	if err != nil {
		return err
	}
	goutil.Go(log.RootFields(), func(ctx context.Context) { _ = http.Serve(ln, mux) }, goutil.InheritCancel)
	return nil
}

func main() {
	if err := startAuthServer(); err != nil {
		smoke.Fail("start auth server: %v", err)
	}
	if err := startResourceServer(); err != nil {
		smoke.Fail("start resource server: %v", err)
	}

	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service

	resp, err := s.Downstream.HTTPClient().Get("http://127.0.0.1:9412/api/hello")
	if err != nil {
		smoke.Fail("request failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "hello from protected resource" {
		smoke.Fail("unexpected hello response: status=%d body=%q", resp.StatusCode, string(body))
	}

	if tok, err := s.Tokens.Token(); err != nil || tok.AccessToken != issuedToken {
		smoke.Fail("token source failed: tok=%v err=%v", tok, err)
	}

	fmt.Println("Response from protected resource:", string(body))
	fmt.Println("observability OK: oauth2 client call traced and logged")
	verifyObservability()
}
