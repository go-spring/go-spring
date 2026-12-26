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

package main

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"go-spring.org/cloud/smoke"
	_ "go-spring.org/starter-pprof"
)

func main() {
	smoke.Run(runTest, "Follow the README commands in another terminal.")

	// Example usage (the pprof starter serves its endpoints on 127.0.0.1:9981
	// by default and requires the configured token):
	//
	// ~ curl -H 'Authorization: Bearer s3cr3t' http://127.0.0.1:9981/debug/pprof/
	// ~ curl -H 'Authorization: Bearer s3cr3t' http://127.0.0.1:9981/debug/pprof/heap
	// ~ curl http://127.0.0.1:9981/debug/pprof/cmdline   # -> 401 Unauthorized
}

// runTest verifies the pprof endpoints are protected by the configured token:
// unauthenticated requests are rejected, and requests carrying the token
// succeed. It then triggers a graceful shutdown. Exits non-zero on any failure.
//
// The parameter is what the self-test is given: the pprof server's address and
// the bearer token guarding it.
func runTest(ctx context.Context, ts *struct {
	Addr  string `value:"${spring.pprof.addr}"`
	Token string `value:"${spring.pprof.token}"`
}) {
	base := "http://" + ts.Addr

	endpoints := []string{
		"/debug/pprof/",
		"/debug/pprof/heap",
		"/debug/pprof/cmdline",
	}

	// Without the token every endpoint must be rejected.
	for _, path := range endpoints {
		resp, err := http.Get(base + path)
		if err != nil {
			smoke.Fail("request failed: %s: %v", path, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			smoke.Fail("expected 401 without token: %s: got %d", path, resp.StatusCode)
		}
		fmt.Println("Rejected without token:", path, resp.Status)
	}

	// With the bearer token the endpoints serve normally.
	for _, path := range endpoints {
		req, err := http.NewRequest(http.MethodGet, base+path, nil)
		if err != nil {
			smoke.Fail("build request %s: %v", path, err)
		}
		req.Header.Set("Authorization", "Bearer "+ts.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			smoke.Fail("request failed: %s: %v", path, err)
		}
		// Drain the body so the connection can be reused / closed cleanly.
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			smoke.Fail("unexpected status: %s: got %d", path, resp.StatusCode)
		}
	}
}
