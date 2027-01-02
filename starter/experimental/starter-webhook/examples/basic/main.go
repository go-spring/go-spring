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

// Package main is the self-contained example for starter-webhook: it starts
// a local HTTP receiver that stands in for a chat-platform webhook, sends a
// notification through the starter, and asserts the payload that arrives on
// the wire. No docker needed — check.sh builds and runs it.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterWebhook "go-spring.org/starter-webhook"
	"go-spring.org/stdlib/goutil"
)

const receiverAddr = "127.0.0.1:18080"

type Service struct {
	Notifier *StarterWebhook.Notifier `autowire:"local"`
}

// received holds the webhook body the receiver in main captured, for runTest
// to inspect.
var received = make(chan map[string]any, 1)

func main() {
	// Stand in for the chat platform: capture the POSTed webhook body.
	mux := http.NewServeMux()
	mux.HandleFunc("/hook", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		select {
		case received <- m:
		default:
		}
		w.WriteHeader(http.StatusOK)
	})
	srv := &http.Server{Addr: receiverAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	goutil.Go(log.RootFields(), func(ctx context.Context) { _ = srv.ListenAndServe() }, goutil.InheritCancel)

	// Service is not referenced by any other object,
	// so we need to register it as a root object.
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest)
	_ = srv.Close()
}

func runTest(ctx context.Context, ts *struct {
	Svc *Service `autowire:""`
}) {
	s := ts.Svc
	if err := s.Notifier.Send(ctx, &StarterWebhook.Notification{Title: "deploy", Text: "example finished"}); err != nil {
		smoke.Fail("SEND failed: %v", err)
	}

	select {
	case m := <-received:
		if m["title"] != "deploy" || m["text"] != "example finished" {
			smoke.Fail("RECEIVE mismatch: %v", m)
		}
		fmt.Println("Webhook delivered:", m)
	case <-time.After(10 * time.Second):
		smoke.Fail("RECEIVE failed: timed out waiting for webhook")
	}

}
