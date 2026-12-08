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

package StarterK8s

import (
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestSettingsBindFlatWhenEmbedded pins the contract every capability starter
// relies on: an ANONYMOUS embedding keeps `kubeconfig` at the enclosing block's
// level — no extra segment appears — and the capability's own key binds beside
// it.
func TestSettingsBindFlatWhenEmbedded(t *testing.T) {
	type capabilityConfig struct {
		Settings
		Namespace string `value:"${namespace:=default}"`
	}

	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"kubeconfig": "/tmp/kubeconfig",
		"namespace":  "ns",
	}))
	var c capabilityConfig
	assert.That(t, conf.Bind(p, &c)).Nil()

	assert.String(t, c.Kubeconfig).Equal("/tmp/kubeconfig")
	assert.String(t, c.Namespace).Equal("ns")
}

// TestSettingsDefaults pins the documented "omitting the key is valid"
// contract: `kubeconfig` defaults to empty, which selects the in-cluster path,
// so a minimal block binds without the key.
func TestSettingsDefaults(t *testing.T) {
	type capabilityConfig struct {
		Settings
	}

	var c capabilityConfig
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{}))
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Kubeconfig).Equal("")
}
