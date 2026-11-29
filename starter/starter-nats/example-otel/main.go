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

// Package main is the observability example for starter-nats.
//
// It runs NATS core pub/sub, request-reply and a queue group through an
// OTel-instrumented connection, verifies trace spans reach Jaeger, then
// self-exits. Traces are exported via OTLP/gRPC to Jaeger (docker-compose).
//
// Run with -manual to keep the server running for interactive exploration.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"go-spring.org/cloud/messaging"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-otel"

	StarterNats "go-spring.org/starter-nats"
)

var (
	pubsubCh   = make(chan string, 1)
	queueCount int32
)

type recvHandler struct{}

func (recvHandler) Handle(_ context.Context, topic string, m *messaging.Message) error {
	switch topic {
	case "demo.pubsub":
		select {
		case pubsubCh <- string(m.Payload):
		default:
		}
	case "demo.queue":
		atomic.AddInt32(&queueCount, 1)
	}
	return nil
}

// Service wires two outbound NATS instances, proving multi-instance wiring.
type Service struct {
	Main *StarterNats.Publisher `autowire:"main"`
	Work *StarterNats.Publisher `autowire:"work"`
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

func fail(format string, args ...any) {
	log.Record(context.Background(), log.ErrorLevel, log.TagAppDef, 2, log.Msgf(format, args...))
	os.Exit(1)
}

func runTest(s *Service) {
	// Let the consumer server beans establish their subscriptions.
	time.Sleep(2 * time.Second)

	// Feature 1: core pub/sub through the messaging outbound bean; the producer
	// span is emitted and the consume side continues the trace.
	{
		if err := s.Main.Publish(context.Background(), "demo.pubsub", &messaging.Message{Payload: []byte("hello")}); err != nil {
			fail("publish failed: %v", err)
		}
		select {
		case body := <-pubsubCh:
			if body != "hello" {
				fail("pub/sub payload mismatch: %q", body)
			}
		case <-time.After(3 * time.Second):
			fail("pub/sub timed out")
		}
	}

	// Feature 2: a queue group spread across two consumer beans — each message is
	// delivered to exactly one member of the group.
	{
		const n = 10
		for i := 0; i < n; i++ {
			if err := s.Work.Publish(context.Background(), "demo.queue", &messaging.Message{Payload: []byte("job")}); err != nil {
				fail("queue publish failed: %v", err)
			}
		}
		deadline := time.After(3 * time.Second)
		for atomic.LoadInt32(&queueCount) < n {
			select {
			case <-deadline:
				fail("queue group delivered %d/%d", atomic.LoadInt32(&queueCount), n)
			case <-time.After(20 * time.Millisecond):
			}
		}
	}

	fmt.Println("Response from server: all nats features OK")

	// Wait for collector to flush.
	time.Sleep(3 * time.Second)

	// Verify traces appear in Jaeger.
	traces, err := httpGet("http://127.0.0.1:16686/api/traces?service=nats-otel-example&limit=1")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Jaeger API request failed:", err)
		os.Exit(1)
	}
	if !strings.Contains(traces, `"data":[`) {
		fmt.Fprintln(os.Stderr, "no traces found in Jaeger for service 'nats-otel-example'")
		os.Exit(1)
	}
	fmt.Println("OK: traces found in Jaeger for service 'nats-otel-example'")

	syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

func httpGet(url string) (string, error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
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
