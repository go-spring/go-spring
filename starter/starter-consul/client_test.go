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

package StarterConsul

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/consul/api"
	"go-spring.org/stdlib/testing/assert"
)

// TestNewIsLazy pins the constructor's contract: well-formed settings build a
// client without touching the network (the SDK dials on first use).
func TestNewIsLazy(t *testing.T) {
	cli, err := New(Settings{Address: "127.0.0.1:1"})
	assert.That(t, err).Nil()
	assert.That(t, cli != nil).True()
}

// TestProbeThroughTheAgent exercises the probe against a real (fake) HTTP
// agent: the success half is a catalog listing, the failure half surfaces it.
func TestProbeThroughTheAgent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.String(t, r.URL.Path).Equal("/v1/catalog/services")
		w.Header().Set("X-Consul-Index", "1")
		_, _ = w.Write([]byte(`{"svc":[]}`))
	}))
	t.Cleanup(srv.Close)
	cli, err := New(Settings{Address: srv.Listener.Addr().String()})
	assert.That(t, err).Nil()
	assert.That(t, cli.Probe(context.Background())).Nil()

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(bad.Close)
	cli, err = New(Settings{Address: bad.Listener.Addr().String()})
	assert.That(t, err).Nil()
	err = cli.Probe(context.Background())
	assert.That(t, err != nil).True()
	assert.String(t, err.Error()).Contains("probe agent")
}

// TestGetCarriesContextAndOptions pins the KV read's two seams: the caller's
// context reaches the request (the SDK takes it through QueryOptions, which
// this layer stages), and the datacenter option is passed through untouched.
func TestGetCarriesContextAndOptions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.String(t, r.URL.Path).Equal("/v1/kv/app/config")
		assert.String(t, r.URL.Query().Get("dc")).Equal("dc1")
		w.Header().Set("X-Consul-Index", "7")
		_, _ = w.Write([]byte(`[{"Key":"app/config","Value":"aGk=","ModifyIndex":7}]`))
	}))
	t.Cleanup(srv.Close)

	cli, err := New(Settings{Address: srv.Listener.Addr().String()})
	assert.That(t, err).Nil()
	pair, meta, err := cli.Get(context.Background(), "app/config", &api.QueryOptions{Datacenter: "dc1"})
	assert.That(t, err).Nil()
	assert.String(t, string(pair.Value)).Equal("hi")
	assert.Number(t, meta.LastIndex).Equal(7)
}
