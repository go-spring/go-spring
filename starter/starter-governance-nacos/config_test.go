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

package StarterGovernanceNacos

import "testing"

// TestGovernanceRoots pins the fixed vocabulary: the locator table's allowed
// entries are exactly the control-plane roots, so a renamed or missing root is
// caught here rather than at a deployment's wiring.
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

func TestDefaultDataID(t *testing.T) {
	got := defaultDataID("order", "circuitbreaker")
	if want := "order-governance-circuitbreaker.yaml"; got != want {
		t.Fatalf("defaultDataID = %q, want %q", got, want)
	}
}

func TestSourceFormat(t *testing.T) {
	tests := []struct {
		explicit string
		name     string
		want     string
	}{
		{"", "governance.yaml", "yaml"},      // inferred from extension
		{"", "governance.json", "json"},      // inferred from extension
		{"", "app-governance", "properties"}, // no extension — properties
		{"", "governance.", "properties"},    // bare dot is not an extension
		{"xml", "governance.yaml", "xml"},    // explicit format wins
		{"xml", "governance", "xml"},         // explicit format without extension
	}
	for _, tt := range tests {
		if got := sourceFormat(tt.explicit, tt.name); got != tt.want {
			t.Errorf("sourceFormat(%q, %q) = %q, want %q", tt.explicit, tt.name, got, tt.want)
		}
	}
}
