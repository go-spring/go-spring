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

// Package main is the observability example for starter-mqtt.
//
// It publishes and consumes through the messaging beans (producer/consumer
// spans), then verifies the round trip and exits. Traces are exported via
// OTLP/gRPC to Jaeger.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"go-spring.org/cloud/messaging"
	"go-spring.org/log"
	"go-spring.org/spring/gs"

	_ "go-spring.org/starter-mqtt"
	_ "go-spring.org/starter-otel"
)

const topic = "go-spring/hello"

// received carries payloads the consumer server delivered to the handler.
var received = make(chan string, 1)

type recvHandler struct{}

func (recvHandler) Handle(_ context.Context, _ string, m *messaging.Message) error {
	select {
	case received <- string(m.Payload):
	default:
	}
	return nil
}

// Service injects the outbound messaging bean the starter exports under the
// instance name "a".
type Service struct {
	Pub messaging.Publisher `autowire:"a"`
}

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

func main() {
	flag.Parse()
	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")

	gs.Provide(&recvHandler{}).Export(gs.As[messaging.Handler]())
	svrBean := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())

	http.HandleFunc("/publish", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		if err := s.publish(r.Context(), "value"); err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte("OK"))
	})

	if !*manual {
		go func() {
			time.Sleep(700 * time.Millisecond)
			runTest(svrBean.Interface().(*Service))
		}()
	} else {
		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. Follow the README commands in another terminal.")
		fmt.Println("Press Ctrl+C to stop.")
	}
	gs.Run()
}

// publish sends one message to the topic through the outbound bean.
func (s *Service) publish(ctx context.Context, payload string) error {
	return s.Pub.Publish(ctx, topic, &messaging.Message{Payload: []byte(payload)})
}

func runTest(s *Service) {
	ctx := context.Background()

	// Let the consumer server establish its subscription before publishing.
	time.Sleep(2 * time.Second)
	if err := s.publish(ctx, "value"); err != nil {
		log.Error(ctx, log.TagAppDef, err, "PUBLISH failed")
		os.Exit(1)
	}

	select {
	case body := <-received:
		if body != "value" {
			log.Error(ctx, log.TagAppDef, fmt.Errorf("CONSUME failed: body=%q", body), "CONSUME failed: body", log.String("body", body))
			os.Exit(1)
		}
		fmt.Println("Response from server:", body)
	case <-time.After(5 * time.Second):
		log.Error(ctx, log.TagAppDef, fmt.Errorf("CONSUME failed: timed out"), "CONSUME failed")
		os.Exit(1)
	}

	syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

// ----------------------------------------------------------------------------
// Change working directory
// ----------------------------------------------------------------------------

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	err := os.Chdir(execDir)
	if err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
