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
	"sync/atomic"
	"time"

	"go-spring.org/cloud/messaging"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	_ "go-spring.org/starter-nats/consumer"
	StarterNATSProducer "go-spring.org/starter-nats/producer"
	_ "go-spring.org/starter-otel"
	otelsmoke "go-spring.org/starter-otel/smoke"
)

// The single handler every consumer bean delivers to; the topic tells it which
// subscription produced the message.
var (
	pubsubCh   = make(chan string, 1)
	queueCount int32
	mwHits     int32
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

// Service wires two outbound NATS instances, proving multi-instance wiring. The
// inbound consumers are separate server beans started by the framework.
type Service struct {
	Main *StarterNATSProducer.Publisher `autowire:"main"`
	Work *StarterNATSProducer.Publisher `autowire:"work"`
}

// beanDef is the slice of the returned bean definition this example needs.
type beanDef interface{ Interface() any }

// svrBean is the Service root; main reads it for the smoke driver.
var svrBean beanDef

func init() {
	gs.Provide(&recvHandler{}).Export(gs.As[messaging.Handler]())
	// One application middleware bean wraps every consumer's handler: consumers
	// inject it by type and run it inside Recover.
	gs.Provide(func() messaging.Middleware {
		return func(next messaging.Handler) messaging.Handler {
			return messaging.HandlerFunc(func(ctx context.Context, topic string, m *messaging.Message) error {
				atomic.AddInt32(&mwHits, 1)
				return next.Handle(ctx, topic, m)
			})
		}
	})
	svrBean = gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())
}

func main() {

	gs.RunSmoke(func() {
		time.Sleep(time.Millisecond * 500)
		runTest(svrBean.Interface().(*Service))
	}, "Follow the README commands in another terminal.")
}

func fail(format string, args ...any) {
	log.Record(context.Background(), log.ErrorLevel, log.TagAppDef, 2, log.Msgf(format, args...))
	os.Exit(1)
}

func runTest(s *Service) {
	// Let the consumer server beans establish their subscriptions.
	time.Sleep(2 * time.Second)

	// Feature 1: core pub/sub through the messaging outbound bean; the consumer
	// server delivers to the single handler with the topic it came from.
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
	// delivered to exactly one member of the group, so the counts must sum to n.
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

	// The middleware bean must wrap every consumer's handler.
	if atomic.LoadInt32(&mwHits) == 0 {
		fail("middleware not applied: no delivery passed through it")
	}
	fmt.Printf("middleware: %d deliveries wrapped\n", atomic.LoadInt32(&mwHits))

	fmt.Println("Response from server: all nats features OK")

	mustStatus("http://127.0.0.1:9370/health", http.StatusOK)
	mustStatus("http://127.0.0.1:9370/readyz", http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")

	if err := otelsmoke.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "nats-example"); err != nil {
		fail("%v", err)
	}
}

func mustStatus(url string, want int) {
	resp, err := http.Get(url)
	if err != nil {
		fail("request %s: %v", url, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		fail("unexpected status for %s: got %d want %d", url, resp.StatusCode, want)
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
