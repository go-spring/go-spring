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

// TestNewClientsetReadsTheKubeconfig pins the file arm: the rest config comes
// from the named file, and the clientset is built without dialing.
func TestNewClientsetReadsTheKubeconfig(t *testing.T) {
	s := Settings{Kubeconfig: kubeconfigFile(t, "https://127.0.0.1:6443")}

	cfg, err := RESTConfig(s)
	assert.That(t, err).Nil()
	assert.String(t, cfg.Host).Equal("https://127.0.0.1:6443")

	cli, err := NewClientset(s)
	assert.That(t, err).Nil()
	assert.That(t, cli != nil).True()
}

// TestRESTConfigRejectsABadKubeconfig pins the boundary: an unreadable
// kubeconfig is a construction error, not a silent fallback to in-cluster.
func TestRESTConfigRejectsABadKubeconfig(t *testing.T) {
	_, err := RESTConfig(Settings{Kubeconfig: filepath.Join(t.TempDir(), "missing")})
	assert.Error(t, err).Matches("load kubeconfig")
}
