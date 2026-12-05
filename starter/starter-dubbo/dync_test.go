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

package StarterDubbo

import (
	"context"
	"testing"
	"time"

	"dubbo.apache.org/dubbo-go/v3/config_center"
	"go-spring.org/cloud/governance/capability/matcher"
	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/starter-dubbo/internal/mapconfig"
)

const testApp = "test-app"

// setConsumer pushes a DubboConsumer document through the poller's source.
// The push itself re-runs the poll (the constructor subscribed); the explicit
// poll() calls at the call sites stay harmless no-ops.
func setConsumer(p *dyncPoller, c DubboConsumer) {
	p.src.(*source.PushSource[consumerDocument]).Push(context.Background(), source.Snapshot[consumerDocument]{Value: consumerDocument{Consumer: c}})
}

// pushLimits pushes a governance limits document through the poller's source.
func pushLimits(p *dyncPoller, doc resilience.TimeoutRetrySettings) {
	p.limSrc.(*source.PushSource[resilience.TimeoutRetrySettings]).Push(context.Background(), source.Snapshot[resilience.TimeoutRetrySettings]{Value: doc})
}

// newTestPoller builds a poller with an empty governance document. Each test
// owns its poller, so it inherits no overrides.
func newTestPoller() *dyncPoller {
	return newDyncPoller(DubboApplication{Name: testApp},
		source.NewPushSource(consumerDocument{}),
		source.NewPushSource(resilience.TimeoutRetrySettings{}))
}

// armedPoller builds a poller whose governance source already holds doc.
func armedPoller(doc resilience.TimeoutRetrySettings) *dyncPoller {
	return newDyncPoller(DubboApplication{Name: testApp},
		source.NewPushSource(consumerDocument{}),
		source.NewPushSource(doc))
}

// getRule fetches an override rule from the config center.
func getRule(t *testing.T, dc *mapconfig.MapDynamicConfiguration, key string) string {
	t.Helper()
	raw, err := dc.GetRule(key+".configurators", config_center.WithGroup("dubbo"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestDyncPoller_NoChange(t *testing.T) {
	dc := mapconfig.Singleton()
	p := newTestPoller()

	setConsumer(p, DubboConsumer{
		References: map[string]DubboReference{
			"greet": {Interface: "greet.GreetService", Timeout: "3000", Retries: 3},
		},
	})

	p.poll()

	snap := dc.Snapshot()
	p.poll()
	snap2 := dc.Snapshot()
	if len(snap) != len(snap2) {
		t.Fatal("second poll with same values should not alter config center")
	}
}

func TestDyncPoller_ChangeDetected(t *testing.T) {
	dc := mapconfig.Singleton()
	p := newTestPoller()
	svcKey := "greet.GreetService::"

	setConsumer(p, DubboConsumer{
		References: map[string]DubboReference{
			"greet": {Interface: "greet.GreetService", LoadBalance: "roundrobin"},
		},
	})
	p.poll()

	setConsumer(p, DubboConsumer{
		References: map[string]DubboReference{
			"greet": {Interface: "greet.GreetService", LoadBalance: "leastactive"},
		},
	})
	p.poll()

	raw := getRule(t, dc, svcKey)
	urls, err := dc.Parser().ParseToUrls(raw)
	if err != nil {
		t.Fatal(err)
	}
	if v := urls[0].GetParam("loadbalance", ""); v != "leastactive" {
		t.Fatalf("expected loadbalance=leastactive, got %q", v)
	}
}

func TestDyncPoller_EmptyRefsSkipped(t *testing.T) {
	dc := mapconfig.Singleton()
	dc.RefreshOverrideRules(nil)
	p := newTestPoller()
	// Retries=-1 = unset (the config-bound default). A zero-value 0 would now
	// mean an explicit "no retries" and legitimately publish an app rule.
	setConsumer(p, DubboConsumer{Retries: -1})

	p.poll()

	keys, _ := dc.GetConfigKeysByGroup("dubbo")
	if keys.Size() != 0 {
		t.Fatal("expected no keys when Consumer is empty")
	}
}

func TestDyncPoller_ClusterAndLoadBalance(t *testing.T) {
	dc := mapconfig.Singleton()
	p := newTestPoller()
	svcKey := "greet.GreetService::"

	setConsumer(p, DubboConsumer{
		References: map[string]DubboReference{
			"greet": {Interface: "greet.GreetService", Cluster: "failfast", LoadBalance: "roundrobin"},
		},
	})
	p.poll()

	raw := getRule(t, dc, svcKey)
	urls, err := dc.Parser().ParseToUrls(raw)
	if err != nil {
		t.Fatal(err)
	}
	url := urls[0]
	if v := url.GetParam("cluster", ""); v != "failfast" {
		t.Fatalf("expected cluster=failfast, got %q", v)
	}
	if v := url.GetParam("loadbalance", ""); v != "roundrobin" {
		t.Fatalf("expected loadbalance=roundrobin, got %q", v)
	}
}

func TestDyncPoller_ConsumerDefaults(t *testing.T) {
	dc := mapconfig.Singleton()
	p := newTestPoller()
	svcKey := "greet.GreetService::"

	setConsumer(p, DubboConsumer{
		LoadBalance:    "roundrobin",
		Cluster:        "failfast",
		RequestTimeout: "5s",
		References: map[string]DubboReference{
			"greet": {Interface: "greet.GreetService", Timeout: "3000"},
		},
	})
	p.poll()

	// Consumer-level defaults published under appName.
	raw := getRule(t, dc, testApp)
	urls, err := dc.Parser().ParseToUrls(raw)
	if err != nil {
		t.Fatal(err)
	}
	url := urls[0]
	if v := url.GetParam("loadbalance", ""); v != "roundrobin" {
		t.Fatalf("expected loadbalance=roundrobin, got %q", v)
	}
	if v := url.GetParam("cluster", ""); v != "failfast" {
		t.Fatalf("expected cluster=failfast, got %q", v)
	}

	// Per-reference overrides published under the service key.
	rawRef := getRule(t, dc, svcKey)
	urlsRef, err := dc.Parser().ParseToUrls(rawRef)
	if err != nil {
		t.Fatal(err)
	}
	if v := urlsRef[0].GetParam("timeout", ""); v != "3000" {
		t.Fatalf("expected timeout=3000 (reference override), got %q", v)
	}
}

func TestDyncPoller_MultipleRefs(t *testing.T) {
	dc := mapconfig.Singleton()
	p := newTestPoller()

	setConsumer(p, DubboConsumer{
		References: map[string]DubboReference{
			"app-a": {Interface: "svc.A", LoadBalance: "random"},
			"app-b": {Interface: "svc.B", LoadBalance: "p2c"},
		},
	})
	p.poll()

	// Each reference gets its own service-level rule — no last-wins merge.
	rawA := getRule(t, dc, "svc.A::")
	urlsA, err := dc.Parser().ParseToUrls(rawA)
	if err != nil {
		t.Fatal(err)
	}
	if v := urlsA[0].GetParam("loadbalance", ""); v != "random" {
		t.Fatalf("expected loadbalance=random for svc.A, got %q", v)
	}

	rawB := getRule(t, dc, "svc.B::")
	urlsB, err := dc.Parser().ParseToUrls(rawB)
	if err != nil {
		t.Fatal(err)
	}
	if v := urlsB[0].GetParam("loadbalance", ""); v != "p2c" {
		t.Fatalf("expected loadbalance=p2c for svc.B, got %q", v)
	}
}

func TestDyncPoller_AllDynamicFields(t *testing.T) {
	dc := mapconfig.Singleton()
	p := newTestPoller()
	svcKey := "svc.Full:1.0:v2" // version=1.0, group=v2 → colonSeparatedKey

	setConsumer(p, DubboConsumer{
		References: map[string]DubboReference{
			"full-app": {
				Interface:     "svc.Full",
				Cluster:       "failover",
				LoadBalance:   "leastactive",
				Group:         "v2",
				Version:       "1.0",
				Serialization: "protobuf",
				Sticky:        true,
				ForceTag:      true,
				Timeout:       "5s",
				Retries:       3,
				Methods: map[string]DubboMethod{
					"GetUser": {
						LoadBalance: "roundrobin",
						Weight:      200,
						Sticky:      true,
						Timeout:     "2s",
						Retries:     1,
					},
				},
			},
		},
	})
	p.poll()

	raw := getRule(t, dc, svcKey)
	urls, err := dc.Parser().ParseToUrls(raw)
	if err != nil {
		t.Fatal(err)
	}
	url := urls[0]

	checks := map[string]string{
		"cluster":                     "failover",
		"loadbalance":                 "leastactive",
		"group":                       "v2",
		"version":                     "1.0",
		"serialization":               "protobuf",
		"sticky":                      "true",
		"force.tag":                   "true",
		"timeout":                     "5s",
		"retries":                     "3",
		"methods.GetUser.loadbalance": "roundrobin",
		"methods.GetUser.weight":      "200",
		"methods.GetUser.sticky":      "true",
		"methods.GetUser.timeout":     "2s",
		"methods.GetUser.retries":     "1",
	}
	for k, expected := range checks {
		if v := url.GetParam(k, ""); v != expected {
			t.Fatalf("expected %s=%s, got %q", k, expected, v)
		}
	}
}

func TestDyncPoller_Init(t *testing.T) {
	dc := mapconfig.Singleton()
	dc.RefreshOverrideRules(nil)
	p := newTestPoller()

	setConsumer(p, DubboConsumer{
		References: map[string]DubboReference{
			"greet": {Interface: "greet.GreetService", Timeout: "3000"},
		},
	})

	if err := p.Init(); err != nil {
		t.Fatal(err)
	}

	// Init must push the initial rules.
	if raw := getRule(t, dc, "greet.GreetService::"); raw == "" {
		t.Fatal("expected initial override push on Init")
	}
}

// TestDyncPoller_SourcePushRepolls pins the constructor subscription: a push
// through the consumer document source alone — no explicit poll, no Init —
// must publish the override rules.
func TestDyncPoller_SourcePushRepolls(t *testing.T) {
	dc := mapconfig.Singleton()
	dc.RefreshOverrideRules(nil)
	p := newTestPoller()

	setConsumer(p, DubboConsumer{
		References: map[string]DubboReference{
			"greet": {Interface: "greet.GreetService", Timeout: "3000"},
		},
	})

	if raw := getRule(t, dc, "greet.GreetService::"); raw == "" {
		t.Fatal("a source push alone must repoll and publish")
	}
}

// TestDyncPoller_LimitsPushRepolls pins the governance source subscription: a
// limits document push changing a dubbo label's limits must repoll and
// re-publish, with no explicit poll at the call site.
func TestDyncPoller_LimitsPushRepolls(t *testing.T) {
	dc := mapconfig.Singleton()
	dc.RefreshOverrideRules(nil)
	p := armedPoller(resilience.TimeoutRetrySettings{})

	setConsumer(p, DubboConsumer{
		References: map[string]DubboReference{
			"greet": {Interface: "greet.GreetService", Timeout: "3000"},
		},
	})

	// A governance push changing the app label's limits re-runs poll and
	// re-publishes the merged rules.
	pushLimits(p, resilience.TimeoutRetrySettings{Services: []resilience.TimeoutRetryService{{
		Service: "dubbo:" + testApp,
		Rules: []resilience.TimeoutRetryRule{{
			ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
			TimeoutRetry: resilience.TimeoutRetry{Timeout: 2 * time.Second, Retry: resilience.Retry{MaxRetries: 4}},
		}},
	}}})

	raw := getRule(t, dc, testApp)
	urls, err := dc.Parser().ParseToUrls(raw)
	if err != nil {
		t.Fatal(err)
	}
	if v := urls[0].GetParam("timeout", ""); v != "2000" {
		t.Fatalf("the limits push repoll must merge the new governance timeout, got %q", v)
	}
}

func TestDyncPoller_SnapshotLast(t *testing.T) {
	p := newTestPoller()
	svcKey := "greet.GreetService::"

	setConsumer(p, DubboConsumer{
		References: map[string]DubboReference{
			"greet": {Interface: "greet.GreetService", LoadBalance: "random", Cluster: "failover"},
		},
	})
	p.poll()

	snap := p.snapshotLast()
	if snap[svcKey]["loadbalance"] != "random" {
		t.Fatalf("expected loadbalance=random in snapshot, got %q", snap[svcKey]["loadbalance"])
	}
	if snap[svcKey]["cluster"] != "failover" {
		t.Fatalf("expected cluster=failover in snapshot, got %q", snap[svcKey]["cluster"])
	}
}

func TestDyncPoller_ConsumerOnly(t *testing.T) {
	dc := mapconfig.Singleton()
	p := newTestPoller()

	setConsumer(p, DubboConsumer{
		LoadBalance: "roundrobin",
		Cluster:     "failfast",
	})
	p.poll()

	raw := getRule(t, dc, testApp)
	urls, err := dc.Parser().ParseToUrls(raw)
	if err != nil {
		t.Fatal(err)
	}
	url := urls[0]
	if v := url.GetParam("loadbalance", ""); v != "roundrobin" {
		t.Fatalf("expected loadbalance=roundrobin, got %q", v)
	}
	if v := url.GetParam("cluster", ""); v != "failfast" {
		t.Fatalf("expected cluster=failfast, got %q", v)
	}
}

func TestDyncPoller_RefWithoutInterface(t *testing.T) {
	dc := mapconfig.Singleton()
	p := newTestPoller()

	setConsumer(p, DubboConsumer{
		LoadBalance: "roundrobin",
		References: map[string]DubboReference{
			"greet": {LoadBalance: "random"},
		},
	})
	p.poll()

	// Reference without Interface is skipped, consumer-level defaults apply.
	raw := getRule(t, dc, testApp)
	urls, err := dc.Parser().ParseToUrls(raw)
	if err != nil {
		t.Fatal(err)
	}
	if v := urls[0].GetParam("loadbalance", ""); v != "roundrobin" {
		t.Fatalf("expected loadbalance=roundrobin (consumer default), got %q", v)
	}
}

func TestDyncPoller_SidePresent(t *testing.T) {
	dc := mapconfig.Singleton()
	p := newTestPoller()
	svcKey := "greet.GreetService::"

	setConsumer(p, DubboConsumer{
		References: map[string]DubboReference{
			"greet": {Interface: "greet.GreetService", LoadBalance: "roundrobin"},
		},
	})
	p.poll()

	raw := getRule(t, dc, svcKey)
	urls, err := dc.Parser().ParseToUrls(raw)
	if err != nil {
		t.Fatal(err)
	}
	// Verify both consumer and provider side items are present.
	if len(urls) != 2 {
		t.Fatalf("expected 2 URLs (consumer+provider), got %d", len(urls))
	}
	consumerSide := urls[0].GetParam("side", "")
	providerSide := urls[1].GetParam("side", "")
	if consumerSide != "consumer" {
		t.Fatalf("expected first URL side=consumer, got %q", consumerSide)
	}
	if providerSide != "provider" {
		t.Fatalf("expected second URL side=provider, got %q", providerSide)
	}
}

// TestDyncPoller_GovernOverride is the Level A test: when a governance center is
// armed, its PolicyFor for each dubbo service label overrides timeout/retries in
// the published override rules, regardless of the dubbo-native values. This is
// how the governance rules document takes over dubbo's dynamic timeout/retry.
func TestDyncPoller_GovernOverride(t *testing.T) {
	dc := mapconfig.Singleton()
	p := armedPoller(resilience.TimeoutRetrySettings{Services: []resilience.TimeoutRetryService{
		// App-level rule: every reference of this app inherits nothing, so the
		// app label carries the center's baseline (2s/4).
		{
			Service: "dubbo:test-app",
			Rules: []resilience.TimeoutRetryRule{{
				ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
				TimeoutRetry: resilience.TimeoutRetry{Timeout: 2 * time.Second, Retry: resilience.Retry{MaxRetries: 4}},
			}},
		},
		// Per-reference override: a different timeout for one service. The key
		// is the full dubbo service label ("dubbo:" + colonSeparatedKey).
		{
			Service: "dubbo:greet.GreetService::",
			Rules: []resilience.TimeoutRetryRule{{
				ActionMatch:  matcher.ActionMatch{Exact: matcher.ServiceScopeAction},
				TimeoutRetry: resilience.TimeoutRetry{Timeout: 500 * time.Millisecond, Retry: resilience.Retry{MaxRetries: 1}},
			}},
		},
	}})

	setConsumer(p, DubboConsumer{
		// Dubbo-native values that the center must override:
		RequestTimeout: "3000", // overridden to 2000 (2s) by center default
		Retries:        9,      // overridden to 4 by center default
		References: map[string]DubboReference{
			"greet": {Interface: "greet.GreetService", Timeout: "9999", Retries: 9},
		},
	})
	p.poll()

	// App-level override: timeout/retries from center Default (2s/4), not 3000/9.
	appRaw := getRule(t, dc, testApp)
	appURLs, err := dc.Parser().ParseToUrls(appRaw)
	if err != nil {
		t.Fatal(err)
	}
	if v := appURLs[0].GetParam("timeout", ""); v != "2000" {
		t.Fatalf("app timeout: center should override to 2000ms, got %q", v)
	}
	if v := appURLs[0].GetParam("retries", ""); v != "4" {
		t.Fatalf("app retries: center should override to 4, got %q", v)
	}

	// Reference-level: the per-reference override (500ms/1) beats the center
	// default, and beats the dubbo-native 9999/9.
	refRaw := getRule(t, dc, "greet.GreetService::")
	refURLs, err := dc.Parser().ParseToUrls(refRaw)
	if err != nil {
		t.Fatal(err)
	}
	if v := refURLs[0].GetParam("timeout", ""); v != "500" {
		t.Fatalf("ref timeout: center override should win at 500ms, got %q", v)
	}
	if v := refURLs[0].GetParam("retries", ""); v != "1" {
		t.Fatalf("ref retries: center override should win at 1, got %q", v)
	}
}

// TestDyncPoller_EmptyGovernIsNoop confirms a document that configures nothing
// (there is no enabled switch any more) leaves the dubbo-native timeout/retries
// untouched - the Level A path is inert.
func TestDyncPoller_EmptyGovernIsNoop(t *testing.T) {
	dc := mapconfig.Singleton()
	// An empty document: the center goes live and the manager is armed, but
	// PolicyFor resolves zero, so nothing is overridden.
	p := armedPoller(resilience.TimeoutRetrySettings{})

	setConsumer(p, DubboConsumer{
		RequestTimeout: "3000", Retries: 2,
		References: map[string]DubboReference{
			"greet": {Interface: "greet.GreetService", Timeout: "3000", Retries: 3},
		},
	})
	p.poll()

	appRaw := getRule(t, dc, testApp)
	appURLs, _ := dc.Parser().ParseToUrls(appRaw)
	if v := appURLs[0].GetParam("timeout", ""); v != "3000" {
		t.Fatalf("empty govern must not override: timeout want 3000, got %q", v)
	}
	if v := appURLs[0].GetParam("retries", ""); v != "2" {
		t.Fatalf("empty govern must not override: retries want 2, got %q", v)
	}
}
