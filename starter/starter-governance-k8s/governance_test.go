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

package StarterGovernanceK8s

import (
	"context"
	"sync"
	"testing"
	"time"

	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

const govRulesV1 = `balancer: round_robin
`

const govRulesV2 = `balancer: least_conn
`

func configMap(doc, version string) *corev1.ConfigMap {
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "gov",
			Namespace:       "default",
			ResourceVersion: version,
		},
		Data: map[string]string{"loadbalance.yaml": doc},
	}
}

func TestK8sSource_PushChain(t *testing.T) {
	cli := fake.NewSimpleClientset(configMap(govRulesV1, "1"))
	hub := &k8sHub{cli: cli, namespace: "default"}
	src, err := newK8sSource[loadbalance.Settings](context.Background(), hub, "gov", "loadbalance.yaml", false)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var pushes int
	var pushed loadbalance.Settings
	var version string
	src.Subscribe(func(_ context.Context, sn source.Snapshot[loadbalance.Settings]) {
		mu.Lock()
		pushed = sn.Value
		version = sn.Version
		pushes++
		mu.Unlock()
	})

	if snap := src.Snapshot(); snap.Value.Balancer != "round_robin" || snap.Version != "1" {
		t.Fatalf("seed snapshot: %+v", snap)
	}

	src.applyObject(context.Background(), configMap(govRulesV2, "2"))
	mu.Lock()
	got, n, ver := pushed.Balancer, pushes, version
	mu.Unlock()
	if n != 1 || got != "least_conn" || ver != "2" {
		t.Fatalf("update should push once: n=%d balancer=%v version=%q", n, got, ver)
	}

	src.applyObject(context.Background(), configMap("consistent-hash-replicas: nope", "3"))
	time.Sleep(10 * time.Millisecond)
	if cfg := src.Snapshot().Value; cfg.Balancer != "least_conn" {
		t.Fatalf("bad document must keep last good snapshot: %+v", cfg)
	}
	mu.Lock()
	n = pushes
	mu.Unlock()
	if n != 1 {
		t.Fatalf("bad document must not push: n=%d", n)
	}

	src.applyObject(context.Background(), configMap(govRulesV2, "4"))
	mu.Lock()
	n = pushes
	mu.Unlock()
	if n != 1 {
		t.Fatalf("identical document must not push: n=%d", n)
	}
}

func TestK8sSource_BadSeedFailsFast(t *testing.T) {
	cli := fake.NewSimpleClientset(configMap("consistent-hash-replicas: nope", "1"))
	hub := &k8sHub{cli: cli, namespace: "default"}
	if _, err := newK8sSource[loadbalance.Settings](context.Background(), hub, "gov", "loadbalance.yaml", false); err == nil {
		t.Fatal("bad seed must fail construction")
	}
}

func TestK8sSource_OptionalMissing(t *testing.T) {
	cli := fake.NewSimpleClientset()
	hub := &k8sHub{cli: cli, namespace: "default"}
	src, err := newK8sSource[loadbalance.Settings](context.Background(), hub, "gov", "loadbalance.yaml", true)
	if err != nil {
		t.Fatal(err)
	}
	if snap := src.Snapshot(); snap.Value.Balancer != "" {
		t.Fatalf("optional missing must seed the zero document: %+v", snap)
	}
}

func twoKeyConfigMap(left, right, version string) *corev1.ConfigMap {
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "gov",
			Namespace:       "default",
			ResourceVersion: version,
		},
		Data: map[string]string{
			"loadbalance.yaml": left,
			"other.yaml":       right,
		},
	}
}

func collectBalancers(src *K8sSource[loadbalance.Settings]) <-chan string {
	ch := make(chan string, 8)
	src.Subscribe(func(_ context.Context, sn source.Snapshot[loadbalance.Settings]) {
		ch <- sn.Value.Balancer
	})
	return ch
}

func waitBalancer(t *testing.T, ch <-chan string, want string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case got := <-ch:
			if got == want {
				return
			}
		case <-deadline:
			t.Fatalf("no pushed balancer %q", want)
		}
	}
}

func TestK8sSource_SharesOneInformerPerConfigMap(t *testing.T) {
	cli := fake.NewSimpleClientset(twoKeyConfigMap(govRulesV1, govRulesV1, "1"))
	hub := &k8sHub{cli: cli, namespace: "default"}
	left, err := newK8sSource[loadbalance.Settings](context.Background(), hub, "gov", "loadbalance.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	right, err := newK8sSource[loadbalance.Settings](context.Background(), hub, "gov", "other.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	leftCh := collectBalancers(left)
	rightCh := collectBalancers(right)
	ctx := context.Background()
	if err := left.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if err := right.Run(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = left.Close()
		_ = right.Close()
		_ = hub.Close()
	}()
	if n := len(hub.watches); n != 1 {
		t.Fatalf("watches = %d, want 1 shared informer for one ConfigMap", n)
	}

	_, err = cli.CoreV1().ConfigMaps("default").Update(ctx,
		twoKeyConfigMap(govRulesV2, govRulesV2, "2"), metav1.UpdateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitBalancer(t, leftCh, "least_conn")
	waitBalancer(t, rightCh, "least_conn")

	// Closing one source detaches only its handler; the other keeps watching.
	if err := left.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = cli.CoreV1().ConfigMaps("default").Update(ctx,
		twoKeyConfigMap(govRulesV2, govRulesV1, "3"), metav1.UpdateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitBalancer(t, rightCh, "round_robin")
	select {
	case got := <-leftCh:
		t.Fatalf("closed source still pushed %q", got)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestK8sSource_SeparateConfigMapsGetSeparateInformers(t *testing.T) {
	cmA := configMap(govRulesV1, "1")
	cmA.Name = "gov-a"
	cmB := configMap(govRulesV1, "1")
	cmB.Name = "gov-b"
	cli := fake.NewSimpleClientset(cmA, cmB)
	hub := &k8sHub{cli: cli, namespace: "default"}
	a, err := newK8sSource[loadbalance.Settings](context.Background(), hub, "gov-a", "loadbalance.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := newK8sSource[loadbalance.Settings](context.Background(), hub, "gov-b", "loadbalance.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := a.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.Run(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = a.Close()
		_ = b.Close()
		_ = hub.Close()
	}()
	if n := len(hub.watches); n != 2 {
		t.Fatalf("watches = %d, want one informer per ConfigMap", n)
	}
}
