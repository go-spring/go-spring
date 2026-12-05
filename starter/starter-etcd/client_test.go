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

// TestClientParamMapsSettings pins the translation into the SDK's config
// block: endpoints, credentials and dial timeout copied, and TLS mapped only
// when enabled (a disabled block stays a nil *tls.Config, the SDK's plaintext
// default).
func TestClientParamMapsSettings(t *testing.T) {
	p, err := ClientParam(Settings{
		Endpoints:   []string{"10.0.0.1:2379", "10.0.0.2:2379"},
		Username:    "u",
		Password:    "p",
		DialTimeout: 3 * time.Second,
	})
	assert.That(t, err).Nil()
	assert.Slice(t, p.Endpoints).Equal([]string{"10.0.0.1:2379", "10.0.0.2:2379"})
	assert.String(t, p.Username).Equal("u")
	assert.String(t, p.Password).Equal("p")
	assert.Number(t, int64(p.DialTimeout)).Equal(int64(3 * time.Second))
	assert.That(t, p.TLS).Nil()
}

// TestClientParamMapsTLS pins the TLS-enabled half: the shared block's
// client-side knobs reach the *tls.Config that gets handed to clientv3.
func TestClientParamMapsTLS(t *testing.T) {
	p, err := ClientParam(Settings{
		Endpoints: []string{"10.0.0.1:2379"},
		TLS:       security.TLSConfig{Enabled: true, InsecureSkipVerify: true, ServerName: "etcd"},
	})
	assert.That(t, err).Nil()
	assert.That(t, p.TLS).NotNil()
	assert.That(t, p.TLS.InsecureSkipVerify).True()
	assert.String(t, p.TLS.ServerName).Equal("etcd")
}

// TestClientParamRequiresEndpoints pins the boundary for a DIRECT caller (the
// binding path already rejects an empty block via `expr:"len($) > 0"`): an
// empty literal must not reach the SDK as zero endpoints.
func TestClientParamRequiresEndpoints(t *testing.T) {
	_, err := ClientParam(Settings{})
	assert.Error(t, err).Matches("endpoints")
}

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
// The deadline is the caller's — the probe honors the ctx it is handed.
func TestProbeSurfacesTheEndpoint(t *testing.T) {
	cli, err := New(Settings{
		Endpoints:   []string{"127.0.0.1:1"},
		DialTimeout: 100 * time.Millisecond,
	})
	assert.That(t, err).Nil()
	t.Cleanup(func() { _ = cli.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	err = cli.Probe(ctx, "127.0.0.1:1")
	assert.That(t, err != nil).True()
	assert.String(t, err.Error()).Contains("127.0.0.1:1")
	assert.String(t, err.Error()).Contains("startup probe failed")
}
