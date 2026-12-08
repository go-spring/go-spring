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
	"path/filepath"

	"go-spring.org/stdlib/errutil"
)

// RootSpec describes one governance control-plane root and its starter YAML
// template. Every template must pass ValidateDoc for its own root.
type RootSpec struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	DocType     string `json:"docType"`
	Template    string `json:"template"`
}

// rootSpecs lists the six peer control-plane roots in display order.
var rootSpecs = []RootSpec{
	{
		Name:        "loadbalance",
		Title:       "负载均衡",
		Description: "出站负载均衡策略与异常节点摘除",
		DocType:     "loadbalance.Settings",
		Template: `balancer: round_robin
dial-failures: 2
request-failures: 5
suspend-for: 30s
max-suspend-for: 300s
services:
  - service: redis:cache
    balancer: consistent_hash
    consistent-hash-replicas: 200
`,
	},
	{
		Name:        "timeoutretry",
		Title:       "超时与重试",
		Description: "出站超时、退避重试与重试预算",
		DocType:     "resilience.TimeoutRetrySettings",
		Template: `services:
  - service: http:order
    rules:
      - action:
          exact: "-"
        timeout: 3s
        connect-timeout: 500ms
        retry:
          max-retries: 2
          initial-interval: 100ms
          multiplier: 2
          max-interval: 1s
          retry-budget: 20
      - action:
          prefix: "GET /orders/"
        timeout: 1s
`,
	},
	{
		Name:        "ratelimit",
		Title:       "出站限流",
		Description: "出站请求速率限制与突发/排队策略",
		DocType:     "resilience.RateLimitSettings",
		Template: `services:
  - service: http:order
    rules:
      - action:
          exact: "-"
        limiter: token-bucket
        rate-limit: 100
        window: 1s
        burst: 20
`,
	},
	{
		Name:        "circuitbreaker",
		Title:       "熔断器",
		Description: "出站错误率/慢调用熔断与半开探测",
		DocType:     "resilience.BreakerSettings",
		Template: `services:
  - service: http:order
    rules:
      - action:
          exact: "-"
        breaker-strategy: error-rate
        error-rate-threshold: 0.5
        min-requests: 20
        breaker-window: 10s
        open-duration: 30s
        half-open-requests: 5
`,
	},
	{
		Name:        "admission",
		Title:       "入站准入",
		Description: "入站最大并发、排队等待与请求超时",
		DocType:     "admission.Settings",
		Template: `max-concurrent: 200
bulkhead-queue-duration: 50ms
timeout: 5s
services:
  - service: http:api
    max-concurrent: 100
    timeout: 3s
`,
	},
	{
		Name:        "fault",
		Title:       "故障注入",
		Description: "出站/入站故障演练（run-id 必填）",
		DocType:     "fault.Document",
		Template: `spring:
  fault:
    run-id: drill-001
    client:
      rules:
        - name: redis-latency
          service: redis:cache
          rate: 0.1
          latency: 50ms
          latency-jitter: 10ms
          max-duration: 5m
          max-affected: 100
          match:
            traffic:
              exact: loadtest
`,
	},
}

// lookupRoot finds a RootSpec by name.
func lookupRoot(name string) (RootSpec, bool) {
	for _, r := range rootSpecs {
		if r.Name == name {
			return r, true
		}
	}
	return RootSpec{}, false
}

// DefaultAddress derives the starter-aligned document address for (backend, root)
// when no explicit target override is supplied.
//
// Formulas mirror the governance source starters verbatim:
//   - etcd:  /<app-name>/governance/<root>.yaml  (starter-governance-etcd)
//   - nacos: <app-name>-governance-<root>.yaml   (starter-governance-nacos)
//   - file:  <dir>/<root>.yaml
func DefaultAddress(kind, appName, dir, root string) (string, error) {
	if _, ok := lookupRoot(root); !ok {
		return "", errutil.Explain(nil, "unknown governance root %q", root)
	}
	switch kind {
	case "file":
		if dir == "" {
			return "", errutil.Explain(nil, "file backend: dir or target path is required")
		}
		return filepath.Join(dir, root+".yaml"), nil
	case "etcd":
		if appName == "" {
			return "", errutil.Explain(nil, "etcd backend: app-name or explicit key target is required")
		}
		return "/" + appName + "/governance/" + root + ".yaml", nil
	case "nacos":
		if appName == "" {
			return "", errutil.Explain(nil, "nacos backend: app-name or explicit dataId target is required")
		}
		return appName + "-governance-" + root + ".yaml", nil
	default:
		return "", errutil.Explain(nil, "unsupported backend %q (want file|etcd|nacos)", kind)
	}
}
