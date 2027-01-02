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

// Package main is the load-test binary for starter-http/client. It spins up an
// in-process HTTP backend (no docker), wires a declarative http-client against
// it, and drives GETs through the shared [loadtest] harness. Governance rule
// hot reload lives in the sibling governance example.
package main

import (
	"context"
	"flag"
	"io"
	"net/http"
	"os"
	"time"

	"go-spring.org/cloud/experimental/loadtest"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	_ "go-spring.org/starter-http/client"
	"go-spring.org/stdlib/goutil"
	"go-spring.org/stdlib/httpclt"
)

var (
	concurrency = flag.Int("concurrency", 8, "concurrent workers")
	duration    = flag.Duration("duration", 5*time.Second, "load duration")
)

const backendAddr = "127.0.0.1:18080"

func main() {
	// In-process backend the declarative client calls. Dedicated ServeMux so it
	// never clashes with the gs built-in server.
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("pong")) })
	srv := &http.Server{Addr: backendAddr, Handler: mux}
	goutil.Go(log.RootFields(), func(ctx context.Context) { _ = srv.ListenAndServe() }, goutil.InheritCancel)
	smoke.Run(runLoad)
}

func runLoad(ctx context.Context) {
	url := "http://" + backendAddr + "/ping"
	op := func(ctx context.Context) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		// Target is the routing key: the call is dispatched by it, so a hand-built
		// request must declare the entry it addresses.
		_, err = httpclt.DoRequest(req, httpclt.Metadata{Target: backendAddr}, func(r io.Reader) error {
			_, _ = io.Copy(io.Discard, r)
			return nil
		})
		return err
	}
	res := loadtest.New().
		Driver(loadtest.ClosedLoop{Concurrency: *concurrency}).
		Duration(*duration).
		Assert("zero-errors", loadtest.AssertErrorRateBelow(0.02)).
		Run(ctx, op)
	res.Print(os.Stdout)
	if !res.Passed() {
		smoke.Fail("load run failed its assertions")
	}
}
