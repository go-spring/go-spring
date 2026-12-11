/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package StarterDiscoveryK8s

import (
	"testing"

	"go-spring.org/cloud/discovery"
	"go-spring.org/spring/gs"
)

// The bean's concrete type is *Backend and it is exported as the family
// interface at registration, so both autowire shapes resolve to one bean and
// the mode implementation stays reachable through the open field.
func TestBeanIsExportedAsDiscovery(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.discovery.orders.backend", "k8s")
		app.Property("spring.discovery.orders.port", "8080")
	}).RunTest(t, func(ts *struct {
		D discovery.Discovery `autowire:"orders"`
		B *Backend            `autowire:"orders"`
	}) {
		if ts.D == nil || ts.B == nil {
			t.Fatal("expected the orders bean to resolve as both discovery.Discovery and *Backend")
		}
		if ts.B.Discovery == nil {
			t.Fatal("the mode implementation must stay reachable through Backend.Discovery")
		}
	})
}
