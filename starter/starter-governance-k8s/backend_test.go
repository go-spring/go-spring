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
	"strings"
	"testing"

	"go-spring.org/stdlib/flatten"
)

func TestPlanRoots(t *testing.T) {
	t.Run("explicit locator is split", func(t *testing.T) {
		plans, err := planRoots(transportConfig{Key: locators{Loadbalance: "config/rules.yaml"}}, flatten.NewProperties(nil))
		if err != nil {
			t.Fatal(err)
		}
		if len(plans) != 1 {
			t.Fatalf("plans = %+v, want one", plans)
		}
		want := rootPlan{root: "loadbalance", name: "config", dataKey: "rules.yaml"}
		if plans[0] != want {
			t.Fatalf("plan = %+v, want %+v", plans[0], want)
		}
	})

	t.Run("app-name derives every root locator", func(t *testing.T) {
		plans, err := planRoots(transportConfig{AppName: "order"}, flatten.NewProperties(nil))
		if err != nil {
			t.Fatal(err)
		}
		if len(plans) != len(governanceRoots) {
			t.Fatalf("plans = %d, want %d", len(plans), len(governanceRoots))
		}
		for _, pl := range plans {
			wantName, wantKey, err := parseLocator(defaultKey("order", pl.root))
			if err != nil {
				t.Fatal(err)
			}
			if !pl.optional || pl.name != wantName || pl.dataKey != wantKey {
				t.Fatalf("derived plan = %+v, want optional %s/%s", pl, wantName, wantKey)
			}
		}
	})

	t.Run("invalid locator is rejected", func(t *testing.T) {
		_, err := planRoots(transportConfig{Key: locators{Loadbalance: "missing-data-key"}}, flatten.NewProperties(nil))
		if err == nil || !strings.Contains(err.Error(), "must be <configmap>/<dataKey>") {
			t.Fatalf("err = %v, want locator format error", err)
		}
	})

	t.Run("unknown root is rejected", func(t *testing.T) {
		_, err := planRoots(transportConfig{}, flatten.NewProperties(map[string]string{keyPrefix + ".bogus": "config/x"}))
		if err == nil || !strings.Contains(err.Error(), "unknown root") {
			t.Fatalf("err = %v, want unknown root", err)
		}
	})

	t.Run("empty key is rejected", func(t *testing.T) {
		_, err := planRoots(transportConfig{}, flatten.NewProperties(map[string]string{keyPrefix + ".loadbalance": ""}))
		if err == nil || !strings.Contains(err.Error(), "empty key") {
			t.Fatalf("err = %v, want empty key", err)
		}
	})

	t.Run("no entry and no app-name fails", func(t *testing.T) {
		_, err := planRoots(transportConfig{}, flatten.NewProperties(nil))
		if err == nil || !strings.Contains(err.Error(), "neither") {
			t.Fatalf("err = %v, want neither-entries error", err)
		}
	})
}
