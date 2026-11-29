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

// Command example is a flagship for starter-kafka that composes the cloud-
// native capability set around a Kafka (franz-go) client:
//
//   - ROUND-TRIP: the client op is a produce -> consume through the broker;
//     publishing through the messaging Producer routes the sync produce path through
//     the selected resilience driver.
//   - RESILIENCE: synchronous produces run through the builtin "default"
//     executor; a burst is rejected with ErrRateLimited.
//   - HEALTH: the app exports its own kafka health.Indicator (Ping probe), which
//     starter-actuator aggregates on :9370 (/readyz reflects the broker).
//   - DYNAMIC CONFIG: a gs.Dync[string] field is bound to a watched file; editing
//     it hot-reloads the value with no restart.
//   - OBSERVABILITY: kotel spans/metrics ride the OTel globals installed by
//     starter-otel when present.
//
// Discovery is intentionally omitted: Kafka seeds its clients with bootstrap
// brokers, so there is no service-name to resolve.
//
// The app self-tests every capability and exits non-zero on failure.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/messaging"
	"go-spring.org/spring/gs"

	_ "go-spring.org/starter-actuator"    // aggregates health.Indicator beans on :9370
	_ "go-spring.org/starter-config-file" // registers the file-watch config provider
	StarterKafka "go-spring.org/starter-kafka"
)

const (
	topic    = "hello"
	mountDir = "./mount"
)

// received carries payloads the consumer server delivered to the handler.
var received = make(chan string, 16)

type recvHandler struct{}

func (recvHandler) Handle(_ context.Context, _ string, m *messaging.Message) error {
	select {
	case received <- string(m.Payload):
	default:
	}
	return nil
}

// Config binds a hot-reloadable label sourced from the watched mount.
type Config struct {
	Label gs.Dync[string] `value:"${demo.label:=none}"`
}

// Service autowires the "a" kafka publisher instance.
type Service struct {
	Pub *StarterKafka.Publisher `autowire:"a"`
}

// Health returns the app's kafka health indicator: the starter itself
// registers no health.Indicator, so exporting one here lets the actuator
// aggregate a Ping probe against the broker.
func (s *Service) Health() *health.Indicator {
	return &health.Indicator{
		Name:   "kafka:a",
		Groups: []health.Group{health.GroupReadiness, health.GroupStartup},
		Probe: func(ctx context.Context) error {
			pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			return s.Pub.Ping(pingCtx)
		},
	}
}

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

func main() {
	flag.Parse()
	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")

	_ = os.RemoveAll(mountDir)
	if err := writeConfigMap("demo.label=hello\n"); err != nil {
		fmt.Fprintln(os.Stderr, "setup mount failed:", err)
		os.Exit(1)
	}

	gs.Provide(&recvHandler{}).Export(gs.As[messaging.Handler]())
	cfg := gs.Provide(&Config{}).Export(gs.As[gs.Rooter]())
	svc := gs.Provide(&Service{}).Export(gs.As[gs.Rooter]())
	gs.Provide((*Service).Health)

	if !*manual {
		go func() {
			time.Sleep(time.Millisecond * 500)
			runTest(svc.Interface().(*Service), cfg.Interface().(*Config))
		}()
	} else {
		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. Follow the README commands in another terminal.")
		fmt.Println("Press Ctrl+C to stop.")
	}
	gs.Run()
}

// publish sends one message through the outbound messaging bean (governed path).
func (s *Service) publish(ctx context.Context, value string) error {
	return s.Pub.Publish(ctx, topic, &messaging.Message{Payload: []byte(value)})
}

func runTest(s *Service, c *Config) {
	ctx := context.Background()

	// --- 1. Health --------------------------------------------------------
	mustStatus("http://127.0.0.1:9370/readyz", http.StatusOK)
	mustStatus("http://127.0.0.1:9370/health", http.StatusOK)
	fmt.Println("health: actuator probes UP (kafka Ping health.Indicator aggregated)")

	// --- 2. Produce -> consume round-trip (the client op) -----------------
	// The consumer server is already subscribed; let group assignment settle
	// before publishing (a fresh group starts at the latest offset).
	time.Sleep(3 * time.Second)
	if err := s.publish(ctx, "cn-value"); err != nil {
		fail("produce: %v", err)
	}
	select {
	case body := <-received:
		if body != "cn-value" {
			fail("consume: body=%q", body)
		}
	case <-time.After(15 * time.Second):
		fail("consume: timed out")
	}
	fmt.Println("round-trip: produced -> consumed through the broker OK")

	// --- 3. Resilience ----------------------------------------------------
	var admitted, rejected int
	for range 40 {
		err := s.publish(ctx, "rl")
		switch {
		case err == nil:
			admitted++
		case errors.Is(err, chain.ErrRateLimited):
			rejected++
		default:
			fail("produce: %v", err)
		}
	}
	if admitted == 0 || rejected == 0 {
		fail("resilience ineffective: admitted=%d rejected=%d", admitted, rejected)
	}
	fmt.Printf("resilience: %d produce admitted, %d rejected with ErrRateLimited\n", admitted, rejected)

	// --- 4. Dynamic configuration ----------------------------------------
	if got := c.Label.Value(); got != "hello" {
		fail("initial label: %q", got)
	}
	fmt.Println("dynamic config: initial label OK")

	want := "updated-" + time.Now().Format("150405")
	if err := writeConfigMap("demo.label=" + want + "\n"); err != nil {
		fail("update mount: %v", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if got := c.Label.Value(); got == want {
			fmt.Println("dynamic config: hot-reload observed:", want)
			syscall.Kill(os.Getpid(), syscall.SIGTERM)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	fail("dynamic config hot-reload timeout")
}

// writeConfigMap writes application.properties into the mount. It writes the
// watched file directly (a WRITE event on the watched dir fires a refresh); the
// k8s-style atomic ..data swap is demonstrated by the starter-config-file
// example, which owns that concern.
func writeConfigMap(propsContent string) error {
	if err := os.MkdirAll(mountDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(mountDir, "application.properties"), []byte(propsContent), 0o644)
}

func mustStatus(url string, want int) {
	resp, err := http.Get(url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "request failed:", url, err)
		os.Exit(1)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		fmt.Fprintf(os.Stderr, "unexpected status for %s: got %d want %d\n", url, resp.StatusCode, want)
		os.Exit(1)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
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
