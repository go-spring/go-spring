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
	"time"

	"github.com/hashicorp/consul/api"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/testing/assert"
)

// TestClientParamMapsSettings pins the translation into the SDK's config,
// including the scheme rule: TLS.Enabled implies https only when the scheme is
// http, and the TLS material maps only when enabled.
func TestClientParamMapsSettings(t *testing.T) {
	cfg, err := ClientParam(Settings{
		Address:    "10.0.0.1:8500",
		Scheme:     "http",
		Token:      "t",
		Datacenter: "dc1",
		Namespace:  "ns",
	})
	assert.That(t, err).Nil()
	assert.String(t, cfg.Address).Equal("10.0.0.1:8500")
	assert.String(t, cfg.Scheme).Equal("http")
	assert.String(t, cfg.Token).Equal("t")
	assert.String(t, cfg.Datacenter).Equal("dc1")
	assert.String(t, cfg.Namespace).Equal("ns")
	assert.String(t, cfg.TLSConfig.CAFile).Equal("")

	cfg, err = ClientParam(Settings{
		Address: "10.0.0.1:8500",
		Scheme:  "http",
		TLS:     security.TLSConfig{Enabled: true, CAFile: "/ca.pem", ServerName: "consul"},
	})
	assert.That(t, err).Nil()
	assert.String(t, cfg.Scheme).Equal("https") // TLS enabled implies https
	assert.String(t, cfg.TLSConfig.Address).Equal("consul")
	assert.String(t, cfg.TLSConfig.CAFile).Equal("/ca.pem")

	// An explicitly named non-http scheme is left untouched.
	cfg, err = ClientParam(Settings{
		Address: "10.0.0.1:8500",
		Scheme:  "https",
		TLS:     security.TLSConfig{Enabled: true},
	})
	assert.That(t, err).Nil()
	assert.String(t, cfg.Scheme).Equal("https")

	// A zero-valued Scheme (a DIRECT caller) lands on the SDK's http default.
	cfg, err = ClientParam(Settings{Address: "10.0.0.1:8500"})
	assert.That(t, err).Nil()
	assert.String(t, cfg.Scheme).Equal("http")
}

// TestClientParamRequiresAnAddress pins the boundary for a DIRECT caller (the
// binding path already rejects an empty block via `expr:"$ != ”"`): an empty
// literal must not reach the SDK, which would otherwise dial its own default
// 127.0.0.1:8500 silently.
func TestClientParamRequiresAnAddress(t *testing.T) {
	_, err := ClientParam(Settings{})
	assert.Error(t, err).Matches("address")
}

// TestClientParamRejectsBadScheme pins format validation: the SDK would splice
// any string into the request URL, so a typo must be caught here instead.
func TestClientParamRejectsBadScheme(t *testing.T) {
	for _, scheme := range []string{"http", "https"} {
		_, err := ClientParam(Settings{Address: "10.0.0.1:8500", Scheme: scheme})
		assert.That(t, err).Nil()
	}
	_, err := ClientParam(Settings{Address: "10.0.0.1:8500", Scheme: "htps"})
	assert.Error(t, err).Matches("scheme")
}

// TestNewIsLazy pins the constructor's contract: well-formed settings build a
// client without touching the network (the SDK dials on first use).
func TestNewIsLazy(t *testing.T) {
	cli, err := New(Settings{Address: "127.0.0.1:1"})
	assert.That(t, err).Nil()
	assert.That(t, cli != nil).True()
}

// TestProbeHonorsCallerDeadline pins the ownership rule: the probe sets no
// timeout of its own, so an agent that accepts the connection but never
// answers is cut off by the ctx the CALLER derived — and only by that.
func TestProbeHonorsCallerDeadline(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		<-release
	}))
	t.Cleanup(func() { close(release); srv.Close() })

	cli, err := New(Settings{Address: srv.Listener.Addr().String()})
	assert.That(t, err).Nil()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = cli.Probe(ctx)
	assert.That(t, time.Since(start) < 5*time.Second).True()
	assert.Error(t, err).Matches("startup probe failed")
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
	assert.String(t, err.Error()).Contains("startup probe failed")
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
