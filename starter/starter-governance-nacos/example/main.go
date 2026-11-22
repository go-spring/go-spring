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

// Command example demonstrates the Nacos governance rule source: the rules live
// in their OWN dataId (not in app.properties and not in a config import),
// watched by starter-governance-nacos. The example seeds a 100ms policy before
// startup, then publishes a 900ms document on the same dataId and observes the
// policy flip — no restart, and no app-wide property re-bind.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"

	_ "go-spring.org/starter-governance-nacos"
)

const (
	dataID    = "gs-govern-demo.yaml"
	group     = "DEFAULT_GROUP"
	nacosAddr = "127.0.0.1:8848"
)

const rulesV1 = `spring:
  governance:
    enabled: true
    client:
      default:
        enabled: true
        timeout: 100ms
        max-retries: 2
`

const rulesV2 = `spring:
  governance:
    enabled: true
    client:
      default:
        enabled: true
        timeout: 900ms
        max-retries: 2
`

// demo reads the resolved policy off the field-injected runtime, so
// a rule push is visible without any client wiring.
type demo struct {
	Center *governance.Runtime `autowire:""`
}

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

func main() {
	flag.Parse()

	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")

	demoBean := gs.Provide(&demo{}).Export(gs.As[gs.Rooter]())
	demo := demoBean.Interface().(*demo)

	// Seed the dataId BEFORE the container starts: the source's construction
	// does an initial GetConfig, so a missing document would fail startup by
	// design.
	if err := publish(rulesV1); err != nil {
		log.Error(log.RootFields(log.String("data_id", dataID)), log.TagAppDef, err, "seed rules failed")
		os.Exit(1)
	}

	if !*manual {
		go func() {
			// Give the source a second to finish seeding its snapshot.
			time.Sleep(time.Second)
			runTest(demo)
		}()
	} else {
		fmt.Println("=== Manual verification mode ===")
		fmt.Println("The app keeps running and prints the resolved policy every second.")
		fmt.Println("Publish a new document to", dataID, " (see README) and watch it flip.")
		fmt.Println("Press Ctrl+C to stop.")

		// The policy has no OnChanged hook, so polling is the observable.
		exec := demo.Center.Resilience.Wrap("demo:service", nil, resilience.TimeoutRetry{})
		go func() {
			tk := time.NewTicker(time.Second)
			defer tk.Stop()
			for range tk.C {
				fmt.Printf("policy: timeout=%v\n", resolvedTimeout(exec))
			}
		}()
	}

	gs.Run()
}

// resolvedTimeout runs a no-op through exec and returns the timeout the call
// resolved under — the public way to observe a pushed policy.
func resolvedTimeout(exec chain.Executor) time.Duration {
	rec := new(chain.Recorder)
	_ = exec.Execute(context.Background(), chain.Operation{Service: "demo:service"}, rec,
		func(context.Context, *chain.Round) error { return nil })
	return rec.LastRound().Timeout
}

// runTest self-asserts the push chain: the cold-loaded 100ms policy, then the
// 900ms policy after publishing v2.
func runTest(d *demo) {
	ctx := log.RootFields(log.String("data_id", dataID))
	center := d.Center
	exec := center.Resilience.Wrap("demo:service", nil, resilience.TimeoutRetry{})

	// Cold load: the seeded document is already in effect.
	timeout := resolvedTimeout(exec)
	if timeout != 100*time.Millisecond {
		err := errutil.Explain(nil, "cold-load mismatch: timeout=%v, want 100ms", timeout)
		log.Error(ctx, log.TagAppDef, err, "cold-load mismatch")
		os.Exit(1)
	}
	fmt.Println("cold-load OK: timeout is", timeout)

	// Hot push: publish v2, then poll until the center applies it.
	if err := publish(rulesV2); err != nil {
		log.Error(ctx, log.TagAppDef, err, "publish rules failed")
		os.Exit(1)
	}
	deadline := time.Now().Add(15 * time.Second)
	tk := time.NewTicker(200 * time.Millisecond)
	defer tk.Stop()
	for range tk.C {
		timeout = resolvedTimeout(exec)
		fmt.Printf("policy: timeout=%v\n", timeout)
		if timeout == 900*time.Millisecond {
			fmt.Println("rule push observed: timeout is now", timeout)
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
			return
		}
		if time.Now().After(deadline) {
			err := errutil.Explain(nil, "rule push timeout: timeout=%v", timeout)
			log.Error(ctx, log.TagAppDef, err, "rule push timeout")
			os.Exit(1)
		}
	}
}

// publish writes the rules document to the watched dataId via the Nacos HTTP
// open API (POST /nacos/v1/cs/configs).
func publish(doc string) error {
	form := url.Values{
		"dataId":  {dataID},
		"group":   {group},
		"content": {doc},
	}
	resp, err := http.PostForm("http://"+nacosAddr+"/nacos/v1/cs/configs", form)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "true" {
		return errutil.Explain(nil, "unexpected response: status=%d body=%q", resp.StatusCode, string(body))
	}
	return nil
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
