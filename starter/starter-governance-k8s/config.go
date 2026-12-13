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

	StarterK8s "go-spring.org/starter-k8s"
	"go-spring.org/stdlib/errutil"
)

// locators is the fixed root→"configmap/dataKey" table. It is a struct, not a
// map, so the allowed root names are statically readable by gs-schema.
type locators struct {
	Loadbalance    string `value:"${loadbalance:=}"`
	TimeoutRetry   string `value:"${timeoutretry:=}"`
	RateLimit      string `value:"${ratelimit:=}"`
	CircuitBreaker string `value:"${circuitbreaker:=}"`
	Admission      string `value:"${admission:=}"`
	Fault          string `value:"${fault:=}"`
}

// transportConfig binds ${spring.governance.source}: Kubernetes connection
// settings, the namespace shared by every document, and one
// "<configmap>/<dataKey>" locator per root.
type transportConfig struct {
	// Backend is the arbiter; only "k8s" binds this block.
	Backend string `value:"${backend}" expr:"$ != ''"`

	// AppName derives a root's locator when no explicit key is set:
	// <app-name>-governance/<root>.yaml.
	AppName string `value:"${app-name:=}"`

	// Settings carries kubeconfig; empty means in-cluster.
	StarterK8s.Settings

	// Namespace is where every governance ConfigMap lives.
	Namespace string `value:"${namespace:=default}"`

	// Format overrides document-format detection for every root.
	Format string `value:"${format:=}"`

	// Key addresses each root's document as <configmap>/<dataKey>.
	Key locators `value:"${key:=}"`
}

// defaultKey derives a root's "<configmap>/<dataKey>" locator.
func defaultKey(app, root string) string {
	return app + "-governance/" + root + ".yaml"
}

// parseLocator splits "<configmap>/<dataKey>".
func parseLocator(s string) (name, dataKey string, err error) {
	name, dataKey, ok := strings.Cut(s, "/")
	if !ok || name == "" || dataKey == "" {
		return "", "", errutil.Explain(nil, "k8s governance locator %q must be <configmap>/<dataKey>", s)
	}
	return name, dataKey, nil
}

// sourceFormat resolves one rule document's format.
func sourceFormat(explicit, name string) string {
	if explicit != "" {
		return explicit
	}
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		if ext := name[i+1:]; ext != "" {
			return ext
		}
	}
	return "properties"
}
