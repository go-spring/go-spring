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

// Command provider registers an HTTP instance and serves /greet. The e2e-http
// consumer discovers it through a real registry, picks it with loadbalance,
// and calls this endpoint.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"

	"go-spring.org/cloud/smoke"
	_ "go-spring.org/starter-discovery-nacos"
)

const addr = "127.0.0.1:9480"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/greet", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"servedBy":"e2e-http","addr":%q}`, addr)
	})

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "listen:", err)
		os.Exit(1)
	}
	go func() {
		_ = http.Serve(ln, mux)
	}()
	fmt.Println("HTTP_LISTENING", addr)

	// Nothing to assert here, the consumer calls this provider. Block until
	// the application stops, so that Main keeps it running.
	smoke.Run(func(ctx context.Context) { <-ctx.Done() }, "Resolves, picks, and calls a real HTTP backend.")
}
