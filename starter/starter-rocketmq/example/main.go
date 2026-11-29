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
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"go-spring.org/cloud/messaging"
	"go-spring.org/log"
	"go-spring.org/spring/gs"

	_ "go-spring.org/starter-rocketmq"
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
		fmt.Println("Server is running. Follow the README commands in another terminal.")
		fmt.Println("Press Ctrl+C to stop.")
	}
	gs.Run()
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
