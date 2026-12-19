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

// Command example demonstrates the Nacos governance rule source: the selection
// rules live in their OWN dataId (not in app.properties and not in a config
// import), watched by starter-governance-nacos. The example seeds round-robin
// before startup, then publishes least-conn on the same dataId and observes the
// selection flip — no restart, and no app-wide property re-bind.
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

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	govlb "go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/loadbalance"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-governance-nacos"
	StarterNacos "go-spring.org/starter-nacos"
	"go-spring.org/stdlib/errutil"
)

const (
	dataID    = "gs-govern-demo-governance-loadbalance.yaml"
	group     = "DEFAULT_GROUP"
	nacosAddr = "127.0.0.1:8848"
)

const rulesV1 = `balancer: round_robin
`

const rulesV2 = `balancer: least_conn
`

// demo reads the resolved policy off the field-injected runtime, so
// a rule push is visible without any client wiring.
type demo struct {
	Center *outbound.Runtime `autowire:""`
}

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

func main() {
	flag.Parse()

	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")

	// Publish through the SDK's gRPC path so the example works on Nacos 2.x
	// and 3.x alike; 3.2+ removed the v1 HTTP config API.
	cli, err := StarterNacos.NewConfigClient(StarterNacos.Settings{
		Servers: []string{nacosAddr},
		Timeout: 5 * time.Second,
	})
	if err != nil {
		log.Error(log.RootFields(log.String("data_id", dataID)), log.TagAppDef, err, "create nacos config client failed")
		os.Exit(1)
	}
	defer func() { _ = cli.Close() }()

	demoBean := gs.Provide(&demo{}).As[gs.Rooter]()
	demo := demoBean.Interface().(*demo)

	// Seed the dataId BEFORE the container starts: the source's construction
	// does an initial GetConfig, so a missing document would fail startup by
	// design.
	if err := publish(cli, rulesV1); err != nil {
		log.Error(log.RootFields(log.String("data_id", dataID)), log.TagAppDef, err, "seed rules failed")
		os.Exit(1)
	}

	if !*manual {
		go func() {
			// Give the source a second to finish seeding its snapshot.
			time.Sleep(time.Second)
			runTest(demo, cli)
		}()
	} else {
		fmt.Println("=== Manual verification mode ===")
		fmt.Println("The app keeps running and prints the resolved selection every second.")
		fmt.Println("Publish a new document to", dataID, " (see README) and watch it flip.")
		fmt.Println("Press Ctrl+C to stop.")

		// The selection has no OnChanged hook, so polling is the observable.
		chain, err := selectionChain(demo.Center)
		if err != nil {
			log.Error(log.RootFields(log.String("data_id", dataID)), log.TagAppDef, err, "build selection chain failed")
			os.Exit(1)
		}
		go func() {
			tk := time.NewTicker(time.Second)
			defer tk.Stop()
			for range tk.C {
				fmt.Printf("balancer: %s\n", chain.Selection().Balancer)
			}
		}()
	}

	gs.Run()
}

// selectionChain builds the demo service's selection chain once. The manager
// owns one chain per service, so the chain is created at startup and polled for
// the selection a pushed document resolves to.
func selectionChain(center *outbound.Runtime) (*govlb.Chain, error) {
	return center.LoadBalance.Chain(context.Background(),
		func(context.Context) ([]discovery.Endpoint, error) {
			return []discovery.Endpoint{{Addr: "10.0.0.1:8080", Healthy: true, Weight: 1}}, nil
		}, "demo:service")
}

// runTest self-asserts the push chain: the cold-loaded round-robin selection,
// then least-conn after publishing v2.
func runTest(d *demo, cli *StarterNacos.ConfigClient) {
	ctx := log.RootFields(log.String("data_id", dataID))

	chain, err := selectionChain(d.Center)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "build selection chain failed")
		os.Exit(1)
	}

	// Cold load: the seeded document is already in effect.
	got := chain.Selection().Balancer
	if got != loadbalance.RoundRobin {
		err := errutil.Explain(nil, "cold-load mismatch: balancer=%q, want %q", got, loadbalance.RoundRobin)
		log.Error(ctx, log.TagAppDef, err, "cold-load mismatch")
		os.Exit(1)
	}
	fmt.Println("cold-load OK: balancer is", got)

	// Hot push: publish v2, then poll until the center applies it.
	if err := publish(cli, rulesV2); err != nil {
		log.Error(ctx, log.TagAppDef, err, "publish rules failed")
		os.Exit(1)
	}
	deadline := time.Now().Add(15 * time.Second)
	tk := time.NewTicker(200 * time.Millisecond)
	defer tk.Stop()
	for range tk.C {
		got = chain.Selection().Balancer
		fmt.Printf("balancer: %s\n", got)
		if got == loadbalance.LeastConn {
			fmt.Println("rule push observed: balancer is now", got)
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
			return
		}
		if time.Now().After(deadline) {
			err := errutil.Explain(nil, "rule push timeout: balancer=%q", got)
			log.Error(ctx, log.TagAppDef, err, "rule push timeout")
			os.Exit(1)
		}
	}
}

// publish writes the rules document to the watched dataId through the SDK's
// gRPC publish path (POST /nacos/v1/cs/configs is gone in Nacos 3.2+).
func publish(cli *StarterNacos.ConfigClient, doc string) error {
	ok, err := cli.PublishConfig(context.Background(), vo.ConfigParam{
		DataId:  dataID,
		Group:   group,
		Content: doc,
	})
	if err != nil {
		return err
	}
	if !ok {
		return errutil.Explain(nil, "nacos publish returned false")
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
