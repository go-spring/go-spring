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
	"net/http"
	"os"
	"time"

	"go-spring.org/cloud/messaging"
	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	_ "go-spring.org/starter-otel"
	_ "go-spring.org/starter-pulsar/consumer"
	_ "go-spring.org/starter-pulsar/producer"
)

const topic = "hello"

var msgs = make(chan string, 1)

type recvHandler struct{}

func (recvHandler) Handle(_ context.Context, _ string, m *messaging.Message) error {
	select {
	case msgs <- string(m.Payload):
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
	gs.Provide(&recvHandler{}).As[messaging.Handler]()
	svrBean = gs.Provide(&Service{}).As[gs.Rooter]()
}

func main() {

	smoke.Main(func() {
		time.Sleep(time.Millisecond * 500)
		runTest(svrBean.Interface().(*Service))
	}, "Follow the README commands in another terminal.")
}

// publish sends one message through the outbound messaging bean (governed path).
func (s *Service) publish(ctx context.Context, value string) error {
	return s.Pub.Publish(ctx, topic, &messaging.Message{Payload: []byte(value)})
}

func runTest(s *Service) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// The consumer server is already subscribed; let the subscriber attach
	// before publishing (a new subscription would otherwise miss the message).
	time.Sleep(2 * time.Second)

	if err := s.publish(ctx, "value"); err != nil {
		log.Error(ctx, log.TagAppDef, err, "PUBLISH failed")
		os.Exit(1)
	}

	select {
	case body := <-msgs:
		if body != "value" {
			log.Error(ctx, log.TagAppDef, fmt.Errorf("CONSUME failed: body=%q", body), "CONSUME failed")
			os.Exit(1)
		}
		fmt.Println("Response from server:", body)
	case <-ctx.Done():
		log.Error(ctx, log.TagAppDef, ctx.Err(), "CONSUME failed: timed out")
		os.Exit(1)
	}

	smoke.Get("http://127.0.0.1:9370/health").AssertStatus(http.StatusOK)
	smoke.Get("http://127.0.0.1:9370/readyz").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")

	if err := telemetry.Verify("http://127.0.0.1:9370/metrics", "go_goroutine_count", "pulsar-example"); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
}

// ----------------------------------------------------------------------------
// Change working directory
// ----------------------------------------------------------------------------
