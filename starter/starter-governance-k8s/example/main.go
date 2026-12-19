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
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	govlb "go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/loadbalance"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-governance-k8s"
	StarterK8s "go-spring.org/starter-k8s"
	"go-spring.org/stdlib/errutil"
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

var manual = flag.Bool("manual", false, "run in manual verification mode (server stays up)")

func main() {
	flag.Parse()

	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")

	demoBean := gs.Provide(&demo{}).As[gs.Rooter]()
	demo := demoBean.Interface().(*demo)

	// Seed the key BEFORE the container starts: the source's construction does
	// an initial Get, so a missing key would fail startup by design.
	if err := publish(rulesV1); err != nil {
		log.Error(log.RootFields(log.String("key", documentKey)), log.TagAppDef, err, "seed rules failed")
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
		fmt.Println("The app keeps running and prints the resolved selection every second.")
		fmt.Println("Publish a new document to", documentKey, " (see README) and watch it flip.")
		fmt.Println("Press Ctrl+C to stop.")

		// The selection has no OnChanged hook, so polling is the observable.
		chain, err := selectionChain(demo.Center)
		if err != nil {
			log.Error(log.RootFields(log.String("key", documentKey)), log.TagAppDef, err, "build selection chain failed")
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
func runTest(d *demo) {
	ctx := log.RootFields(log.String("key", documentKey))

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
	if err := publish(rulesV2); err != nil {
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
