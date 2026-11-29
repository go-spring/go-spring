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

// Package main is the observability example for starter-rocketmq.
//
// It publishes/consumes RocketMQ messages through an OTel-instrumented client,
// verifies trace spans reach Jaeger, then self-exits. Traces are exported via
// OTLP/gRPC to Jaeger (docker-compose).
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
	"syscall"
	"time"

	"go-spring.org/cloud/messaging"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-otel"

	_ "go-spring.org/starter-rocketmq"
)

const topic = "hello"

var msgs = make(chan *messaging.Message, 1)

type recvHandler struct{}

func (recvHandler) Handle(_ context.Context, _ string, m *messaging.Message) error {
	select {
	case msgs <- m:
	default:
	}
	return nil
}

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

	if !*manual {
		go func() {
			time.Sleep(time.Millisecond * 500)
			runTest(svrBean.Interface().(*Service))
		}()
	} else {
		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. Open Jaeger at http://localhost:16686")
		fmt.Println("Press Ctrl+C to stop.")
	}
	gs.Run()
}

func runTest(s *Service) {
	ctx := context.Background()

	// Give the consumer group time to rebalance before publishing.
	time.Sleep(3 * time.Second)

	if err := s.Pub.Publish(ctx, topic, &messaging.Message{Payload: []byte("value")}); err != nil {
		log.Error(ctx, log.TagAppDef, err, "PUBLISH failed")
		os.Exit(1)
	}
	select {
	case msg := <-msgs:
		if string(msg.Payload) != "value" {
			log.Error(ctx, log.TagAppDef, fmt.Errorf("CONSUME failed: body=%q", msg.Payload), "CONSUME failed")
			os.Exit(1)
		}
		fmt.Println("Response from server:", string(msg.Payload))
	case <-time.After(20 * time.Second):
		log.Error(ctx, log.TagAppDef, fmt.Errorf("CONSUME failed: timed out"), "CONSUME failed")
		os.Exit(1)
	}

	// Wait for the collector to flush, then verify traces reach Jaeger.
	time.Sleep(3 * time.Second)
	if err := verifyJaeger(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("OK: traces found in Jaeger for service 'rocketmq-otel-example'")

	syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

func verifyJaeger() error {
	traces, err := httpGet("http://127.0.0.1:16686/api/traces?service=rocketmq-otel-example&limit=1")
	if err != nil {
		return fmt.Errorf("Jaeger API request failed: %w", err)
	}
	if !strings.Contains(traces, `"data":[`) {
		return fmt.Errorf("no traces found in Jaeger for service 'rocketmq-otel-example'")
	}
	return nil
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
