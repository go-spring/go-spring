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
	"fmt"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	govlb "go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/loadbalance"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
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

func main() {
	// Seed the dataId BEFORE the container starts: the source's construction
	// does an initial GetConfig, so a missing document would fail startup by
	// design.
	if err := publish(rulesV1); err != nil {
		smoke.Fail("seed rules failed: data_id=%v, err=%v", dataID, err)
	}

	smoke.Run(runTest, fmt.Sprintf("the app prints the resolved selection every second; publish a new document to %s (see README) and watch it flip", dataID))
}

// selectionChain builds the demo service's selection chain once. The manager
// owns one chain per service, so the chain is created at startup and polled for
// the selection a pushed document resolves to.
func selectionChain(center *outbound.Runtime) (*govlb.Chain, error) {
	return center.LoadBalance.Chain(log.RootFields(),
		func(context.Context) ([]discovery.Endpoint, error) {
			return []discovery.Endpoint{{Addr: "10.0.0.1:8080", Healthy: true, Weight: 1}}, nil
		}, "demo:service")
}

// runTest self-asserts the push chain: the cold-loaded round-robin selection,
// then least-conn after publishing v2. The selection has no OnChanged hook,
// so the test polls the chain it built.
func runTest(ctx context.Context, ts *struct {
	Center *outbound.Runtime `autowire:""`
}) {
	chain, err := selectionChain(ts.Center)
	if err != nil {
		smoke.Fail("build selection chain failed: %v", err)
	}

	// Cold load: the seeded document is already in effect.
	got := chain.Selection().Balancer
	if got != loadbalance.RoundRobin {
		smoke.Fail("cold-load mismatch: balancer=%q, want %q", got, loadbalance.RoundRobin)
	}
	fmt.Println("cold-load OK: balancer is", got)

	// Hot push: publish v2, then poll until the center applies it.
	if err := publish(rulesV2); err != nil {
		smoke.Fail("publish rules failed: %v", err)
	}
	smoke.Until(func() bool {
		return chain.Selection().Balancer == loadbalance.LeastConn
	}, 15*time.Second, "rule push to least_conn")
	got = chain.Selection().Balancer
	fmt.Println("rule push observed: balancer is now", got)
}

// publish writes the rules document to the watched dataId through a client
// on the SDK's gRPC path, so the example works on Nacos 2.x and 3.x alike
// (POST /nacos/v1/cs/configs is gone in Nacos 3.2+).
func publish(doc string) error {
	cli, err := StarterNacos.NewConfigClient(StarterNacos.Settings{
		Servers: []string{nacosAddr},
		Timeout: 5 * time.Second,
	})
	if err != nil {
		return err
	}
	defer func() { _ = cli.Close() }()
	ok, err := cli.PublishConfig(log.RootFields(), vo.ConfigParam{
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
