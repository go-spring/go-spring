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

// Package main is starter-http/client's basic example: one generated
// declarative client calls a fixed direct address. Service discovery,
// governance and observability each live in their own sibling example.
package main

import (
	"context"
	"fmt"
	"net/http"

	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	_ "go-spring.org/starter-http/client"
	"go-spring.org/starter-http/client/examples/basic/proto"
	"go-spring.org/stdlib/goutil"
)

const addrBackend = "127.0.0.1:9471"

func main() {
	goutil.Go(log.RootFields(), func(ctx context.Context) {
		mux := http.NewServeMux()
		mux.HandleFunc("/greet", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w,
				`{"message":"Hello, %s!","servedBy":"backend","traceParent":""}`,
				r.URL.Query().Get("name"))
		})
		_ = http.ListenAndServe(addrBackend, mux)
	}, goutil.InheritCancel)

	smoke.Run(runTest)
}

func runTest(ctx context.Context) {
	client := &proto.Client{Target: addrBackend}
	_, out, err := client.Greet(ctx, &proto.GreetReq{Name: "Ada"})
	if err != nil {
		smoke.Fail("direct call failed: %v", err)
	}
	if out.Message != "Hello, Ada!" || out.ServedBy != "backend" {
		smoke.Fail("unexpected direct response: %+v", out)
	}
	fmt.Printf("direct OK: message=%q servedBy=%s\n", out.Message, out.ServedBy)
}
