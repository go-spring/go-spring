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

package StarterEtcd

import (
	"context"
	"testing"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/testing/assert"
)

// TestNewIsLazy pins the constructor's contract: well-formed settings build a
// client without touching the network (clientv3 dials on first use), and a
// broken TLS block fails at construction instead.
func TestNewIsLazy(t *testing.T) {
	cli, err := New(Settings{Endpoints: []string{"127.0.0.1:1"}})
	assert.That(t, err).Nil()
	assert.That(t, cli != nil).True()
	_ = cli.Close()

	bad := Settings{
		Endpoints: []string{"127.0.0.1:1"},
		TLS:       security.TLSConfig{Enabled: true, CAFile: "/nonexistent/ca.pem"},
	}
	_, err = New(bad)
	assert.Error(t, err).Matches("build TLS")
}

// TestProbeSurfacesTheEndpoint pins the fail-fast probe's failure half against
// a closed port: it reports the probed endpoint, so a bad config names itself.
func TestProbeSurfacesTheEndpoint(t *testing.T) {
	cli, err := New(Settings{
		Endpoints:   []string{"127.0.0.1:1"},
		DialTimeout: 100 * time.Millisecond,
	})
	assert.That(t, err).Nil()
	t.Cleanup(func() { _ = cli.Close() })

	err = cli.Probe(context.Background(), "127.0.0.1:1", 500*time.Millisecond)
	assert.That(t, err != nil).True()
	assert.String(t, err.Error()).Contains("127.0.0.1:1")
	assert.String(t, err.Error()).Contains("startup probe failed")
}
