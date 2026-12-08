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
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/messaging"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
	_ "go-spring.org/starter-rocketmq/consumer"
	_ "go-spring.org/starter-rocketmq/producer"
)

const topic = "hello"

// msgs carries messages the consumer server delivered to the handler.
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
	Pub messaging.Publisher `autowire:"b"`
}

// beanDef is the slice of the returned bean definition this example needs.
type beanDef interface{ Interface() any }

// svrBean is the Service root; main reads it for the smoke driver.
var svrBean beanDef

func init() {
	gs.Provide(&recvHandler{}).Export(gs.As[messaging.Handler]())
	svrBean = gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())
}

func main() {

	gs.RunSmoke(func() {
		time.Sleep(time.Millisecond * 500)
		runTest(svrBean.Interface().(*Service))
	}, "Follow the README commands in another terminal.")
}

// runTest publishes a message through the outbound bean and waits for the
// consumer server to deliver it back, proving the produce/push-consume round
// trip (and trace injection/extraction plus the load-test marker) works.
func runTest(s *Service) {
	ctx := context.Background()

	// Start returns before the first rebalance completes; a new group starts
	// from the queue's last offset, so publish only once assignment is done.
	time.Sleep(3 * time.Second)

	err := s.Pub.Publish(ctx, topic, &messaging.Message{
		Key:     "k1",
		Payload: []byte("value"),
		Headers: map[string]string{"from": "example"},
	})
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "PUBLISH failed")
		os.Exit(1)
	}

	select {
	case msg := <-msgs:
		if string(msg.Payload) != "value" || msg.Headers["from"] != "example" {
			log.Error(ctx, log.TagAppDef, fmt.Errorf("CONSUME failed: body=%q headers=%v", msg.Payload, msg.Headers), "CONSUME failed: body", log.Any("payload", msg.Payload), log.Any("headers", msg.Headers))
			os.Exit(1)
		}
		fmt.Println("Response from server:", string(msg.Payload))
	case <-time.After(20 * time.Second):
		log.Error(ctx, log.TagAppDef, fmt.Errorf("CONSUME failed: timed out waiting for message"), "CONSUME failed: timed out waiting for message")
		os.Exit(1)
	}

	mustStatus("http://127.0.0.1:9370/health", http.StatusOK)
	mustStatus("http://127.0.0.1:9370/readyz", http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")

	if err := otelsmoke.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "rocketmq-example"); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
}

func mustStatus(url string, want int) {
	resp, err := http.Get(url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: request %s: %v\n", url, err)
		os.Exit(1)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		fmt.Fprintf(os.Stderr, "FAIL: unexpected status for %s: got %d want %d\n", url, resp.StatusCode, want)
		os.Exit(1)
	}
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
