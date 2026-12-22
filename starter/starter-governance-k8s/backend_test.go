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
	"testing"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

type backendProbe struct{}

func TestBackendSelection(t *testing.T) {
	const prefix = "spring.governance.source"

	t.Run("matching backend assembles the source", func(t *testing.T) {
		err := gs.Configure(func(app gs.App) {
			app.Property(prefix+".backend", "k8s")
			app.Property(prefix+".key.loadbalance", "config/rules.yaml")
			app.Provide(func(*k8sHub) *backendProbe { return &backendProbe{} })
		}).Validate()
		assert.Error(t, err).Nil()
	})

	t.Run("matching backend validates the rest of its config", func(t *testing.T) {
		err := gs.Configure(func(app gs.App) {
			app.Property(prefix+".backend", "k8s")
			app.Property(prefix+".key.loadbalance", "missing-data-key")
		}).Validate()
		assert.Error(t, err).Matches(`must be <configmap>/<dataKey>`)
	})

	t.Run("other backend skips without validating this config", func(t *testing.T) {
		err := gs.Configure(func(app gs.App) {
			app.Property(prefix+".backend", "other")
			app.Property(prefix+".key.loadbalance", "missing-data-key")
		}).Validate()
		assert.Error(t, err).Nil()
	})

	t.Run("other backend does not assemble", func(t *testing.T) {
		err := gs.Configure(func(app gs.App) {
			app.Property(prefix+".backend", "other")
			app.Provide(func(*k8sHub) *backendProbe { return &backendProbe{} })
		}).Validate()
		assert.Error(t, err).Matches("no bean")
	})

	t.Run("missing backend fails", func(t *testing.T) {
		err := gs.Configure(func(app gs.App) {
			app.Property(prefix+".key.loadbalance", "config/rules.yaml")
		}).Validate()
		assert.Error(t, err).Matches(`"spring.governance.source.backend" is required`)
	})

	t.Run("empty backend fails", func(t *testing.T) {
		err := gs.Configure(func(app gs.App) {
			app.Property(prefix+".backend", "")
			app.Property(prefix+".key.loadbalance", "config/rules.yaml")
		}).Validate()
		assert.Error(t, err).Matches(`"spring.governance.source.backend" is required`)
	})
}
