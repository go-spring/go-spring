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
	"os"
	"path/filepath"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

// kubeconfigFile writes a minimal kubeconfig pointing at apiServer and returns
// its path.
func kubeconfigFile(t *testing.T, apiServer string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config")
	body := `apiVersion: v1
kind: Config
clusters:
- cluster: {server: ` + apiServer + `}
  name: c
contexts:
- context: {cluster: c, user: u}
  name: ctx
current-context: ctx
users:
- name: u
  user: {token: x}
`
	assert.That(t, os.WriteFile(p, []byte(body), 0o600)).Nil()
	return p
}

// TestRestConfigReadsTheKubeconfigFile pins the file arm of the one connection
// decision: a configured path wins over the in-cluster ServiceAccount, and the
// host is exactly what the file says.
func TestRestConfigReadsTheKubeconfigFile(t *testing.T) {
	s := Settings{Kubeconfig: kubeconfigFile(t, "https://127.0.0.1:6443")}

	cfg, err := restConfig(s)
	assert.That(t, err).Nil()
	assert.String(t, cfg.Host).Equal("https://127.0.0.1:6443")
}

// TestRestConfigRejectsABadKubeconfig pins the boundary: an unreadable
// kubeconfig is a construction error, not a silent fallback to in-cluster.
func TestRestConfigRejectsABadKubeconfig(t *testing.T) {
	_, err := restConfig(Settings{Kubeconfig: filepath.Join(t.TempDir(), "missing")})
	assert.Error(t, err).Matches("load kubeconfig")
}

// TestRestConfigFallsBackToInCluster pins the other arm: an empty path selects
// the in-cluster ServiceAccount config, and outside a cluster that fails at
// construction — not on first use — with a message naming the fix. The env
// vars are cleared so the result does not depend on where the test runs.
func TestRestConfigFallsBackToInCluster(t *testing.T) {
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	t.Setenv("KUBERNETES_SERVICE_PORT", "")

	_, err := restConfig(Settings{})
	assert.Error(t, err).Matches("in-cluster")
	assert.Error(t, err).Matches("set kubeconfig")
}

// TestRestConfigKeepsClientGoDefaults pins that this layer must not bake in
// rate limits of its own. Zero means "keep client-go's default" (5 QPS / 10
// burst), so a future audit cannot quietly reintroduce a public tuning key.
func TestRestConfigKeepsClientGoDefaults(t *testing.T) {
	s := Settings{Kubeconfig: kubeconfigFile(t, "https://127.0.0.1:6443")}

	cfg, err := restConfig(s)
	assert.That(t, err).Nil()
	assert.That(t, cfg.QPS).Equal(float32(0))
	assert.That(t, cfg.Burst).Equal(0)
}

// TestNewClientsetDoesNotDial pins the lazy contract in the README: an address
// nothing listens on still builds. The first real API call is the reachability
// check (and the RBAC check), so construction must not spend one.
func TestNewClientsetDoesNotDial(t *testing.T) {
	s := Settings{Kubeconfig: kubeconfigFile(t, "https://127.0.0.1:1")}

	cli, err := NewClientset(s)
	assert.That(t, err).Nil()
	assert.That(t, cli != nil).True()
}

// TestUseGoSpringLoggingIsIdempotent pins the sync.Once contract every
// capability starter relies on: each constructor calls it unconditionally, so
// a second call must be a no-op — not a panic, and not a re-installed logger.
func TestUseGoSpringLoggingIsIdempotent(t *testing.T) {
	UseGoSpringLogging()
	UseGoSpringLogging()
}
