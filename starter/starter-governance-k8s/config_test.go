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

import "testing"

func TestGovernanceRoots(t *testing.T) {
	want := []string{"admission", "circuitbreaker", "fault", "loadbalance", "ratelimit", "timeoutretry"}
	if len(governanceRoots) != len(want) {
		t.Fatalf("governanceRoots has %d roots, want %d", len(governanceRoots), len(want))
	}
	for _, root := range want {
		if _, ok := governanceRoots[root]; !ok {
			t.Errorf("governanceRoots is missing %q", root)
		}
	}
}

func TestDefaultKey(t *testing.T) {
	got := defaultKey("order", "circuitbreaker")
	if want := "order-governance/circuitbreaker.yaml"; got != want {
		t.Fatalf("defaultKey = %q, want %q", got, want)
	}
}

func TestParseLocator(t *testing.T) {
	name, key, err := parseLocator("order-governance/loadbalance.yaml")
	if err != nil || name != "order-governance" || key != "loadbalance.yaml" {
		t.Fatalf("parseLocator = %q, %q, %v", name, key, err)
	}
	if _, _, err := parseLocator("missing-slash"); err == nil {
		t.Fatal("locator without a data key must fail")
	}
}

func TestSourceFormat(t *testing.T) {
	tests := []struct {
		explicit string
		name     string
		want     string
	}{
		{"", "loadbalance.yaml", "yaml"},
		{"", "loadbalance.json", "json"},
		{"", "loadbalance", "properties"},
		{"xml", "loadbalance.yaml", "xml"},
	}
	for _, tt := range tests {
		if got := sourceFormat(tt.explicit, tt.name); got != tt.want {
			t.Errorf("sourceFormat(%q, %q) = %q, want %q", tt.explicit, tt.name, got, tt.want)
		}
	}
}
