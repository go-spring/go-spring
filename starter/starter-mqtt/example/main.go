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
	_ "go-spring.org/starter-mqtt/consumer"
	_ "go-spring.org/starter-mqtt/producer"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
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

// beanDef is the slice of the returned bean definition this example needs.
type beanDef interface{ Interface() any }

// svrBean is the Service root; main reads it for the smoke driver.
var svrBean beanDef

func init() {
	gs.Provide(&recvHandler{}).Export(gs.As[messaging.Handler]())
	svrBean = gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())
}

func main() {

	http.HandleFunc("/publish", func(w http.ResponseWriter, r *http.Request) {
		s := svrBean.Interface().(*Service)
		if err := s.publish(r.Context(), "value"); err != nil {
			_, _ = w.Write([]byte(err.Error()))
			return
		}
		_, _ = w.Write([]byte("OK"))
	})

	gs.RunSmoke(func() {
		time.Sleep(700 * time.Millisecond)
		runTest(svrBean.Interface().(*Service))
	}, "Follow the README commands in another terminal.")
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

	mustStatus("http://127.0.0.1:9370/health", http.StatusOK)
	mustStatus("http://127.0.0.1:9370/readyz", http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")

	if err := otelsmoke.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "mqtt-example"); err != nil {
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
