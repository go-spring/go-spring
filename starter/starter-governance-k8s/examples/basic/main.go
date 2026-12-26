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

// Command example demonstrates the Kubernetes governance rule source: the
// selection rules live in their OWN ConfigMap data key (not in app.properties
// and not in a config import), watched by starter-governance-k8s. The example
// seeds round-robin before startup, then publishes least-conn on the same key
// and observes the selection flip — no restart, and no app-wide property
// re-bind.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	govlb "go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/loadbalance"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-governance-k8s"
	StarterK8s "go-spring.org/starter-k8s"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	configMapName = "gs-govern-demo-governance"
	namespace     = "default"
	documentKey   = "loadbalance.yaml"
)

var kubeconfig = os.Getenv("KUBECONFIG")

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
	gs.Provide(&demo{}).As[gs.Rooter]()

	// Seed the key BEFORE the container starts: the source's construction does
	// an initial Get, so a missing key would fail startup by design.
	if err := publish(rulesV1); err != nil {
		smoke.Fail("seed rules failed: key=%v, err=%v", documentKey, err)
	}

	smoke.Run(runTest, fmt.Sprintf("the app prints the resolved selection every second; publish a new document to %s (see README) and watch it flip", documentKey))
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

// publish writes the rules document to the watched ConfigMap data key.
func publish(doc string) error {
	cli, err := StarterK8s.NewClientset(StarterK8s.Settings{Kubeconfig: kubeconfig})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(log.RootFields(log.String("configmap", configMapName)), 5*time.Second)
	defer cancel()

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: configMapName, Namespace: namespace},
		Data:       map[string]string{documentKey: doc},
	}
	_, err = cli.CoreV1().ConfigMaps(namespace).Create(ctx, cm, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		cur, getErr := cli.CoreV1().ConfigMaps(namespace).Get(ctx, configMapName, metav1.GetOptions{})
		if getErr != nil {
			return getErr
		}
		cm.ResourceVersion = cur.ResourceVersion
		_, err = cli.CoreV1().ConfigMaps(namespace).Update(ctx, cm, metav1.UpdateOptions{})
	}
	return err
}
