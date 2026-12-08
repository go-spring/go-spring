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
	"testing"
)

func TestValidateDoc_AllTemplatesValid(t *testing.T) {
	if len(rootSpecs) != 6 {
		t.Fatalf("expected 6 governance roots, got %d", len(rootSpecs))
	}
	for _, spec := range rootSpecs {
		t.Run(spec.Name, func(t *testing.T) {
			if err := ValidateDoc(spec.Name, spec.Name+".yaml", "", []byte(spec.Template)); err != nil {
				t.Fatalf("template for root %q failed validation: %v", spec.Name, err)
			}
		})
	}
}

func TestValidateDoc_PropertiesFormat(t *testing.T) {
	doc := "spring.fault.run-id=drill-prop\nspring.fault.client.rules=\n"
	if err := ValidateDoc("fault", "fault.properties", "", []byte(doc)); err != nil {
		t.Fatalf("expected valid properties fault doc, got: %v", err)
	}
	if err := ValidateDoc("fault", "no-ext", "properties", []byte(doc)); err != nil {
		t.Fatalf("expected explicit properties format to succeed, got: %v", err)
	}
}

func TestValidateDoc_InvalidCases(t *testing.T) {
	cases := []struct {
		name   string
		root   string
		doc    string
		format string
	}{
		{
			name: "unknown root",
			root: "nonexistent",
			doc:  "balancer: round_robin\n",
		},
		{
			name: "malformed yaml",
			root: "loadbalance",
			doc:  "balancer: [unclosed\n",
		},
		{
			name: "loadbalance replicas out of range",
			root: "loadbalance",
			doc:  "balancer: consistent_hash\nconsistent-hash-replicas: 0\n",
		},
		{
			name: "timeoutretry negative timeout",
			root: "timeoutretry",
			doc:  "services:\n  - service: http:order\n    rules:\n      - action:\n          exact: \"-\"\n        timeout: -1s\n",
		},
		{
			name: "ratelimit negative rate",
			root: "ratelimit",
			doc:  "services:\n  - service: http:order\n    rules:\n      - action:\n          exact: \"-\"\n        rate-limit: -5\n",
		},
		{
			name: "circuitbreaker invalid strategy",
			root: "circuitbreaker",
			doc:  "services:\n  - service: http:order\n    rules:\n      - action:\n          exact: \"-\"\n        breaker-strategy: bogus\n",
		},
		{
			name: "admission missing service",
			root: "admission",
			doc:  "services:\n  - max-concurrent: 10\n",
		},
		{
			name: "fault missing run-id",
			root: "fault",
			doc:  "spring:\n  fault:\n    client:\n      rules: []\n",
		},
		{
			name: "fault unnamed rule",
			root: "fault",
			doc:  "spring:\n  fault:\n    run-id: drill-1\n    client:\n      rules:\n        - service: redis:cache\n          rate: 0.5\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateDoc(tc.root, tc.root+".yaml", tc.format, []byte(tc.doc)); err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}
