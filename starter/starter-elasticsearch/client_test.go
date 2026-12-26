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

package StarterElasticsearch

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/elastic/go-elasticsearch/v8"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	balancer "go-spring.org/cloud/loadbalance"
	"go-spring.org/stdlib/testing/assert"
)

// captureRT records the URL host the routing transport finally dialed.
type captureRT struct{ host string }

func (c *captureRT) RoundTrip(r *http.Request) (*http.Response, error) {
	c.host = r.URL.Host
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"X-Elastic-Product": []string{"Elasticsearch"}},
		Body:       io.NopCloser(strings.NewReader("")),
	}, nil
}

// TestRoutedTransportRewritesOntoRoundPeer pins the addressing seam: the peer
// the round picked replaces the host the library chose, and the original request
// is not mutated (the resilience layer reuses it across attempts).
func TestRoutedTransportRewritesOntoRoundPeer(t *testing.T) {
	base := &captureRT{}
	rt := &routedTransport{base: base}

	req, err := http.NewRequest(http.MethodGet, "http://seed:9200/index/_search", nil)
	assert.That(t, err).Nil()

	rec := &chain.Recorder{}
	rd := rec.NewRound()
	rd.Peer = chain.NewPeer(discovery.Endpoint{Addr: "10.0.0.2:9200"}, nil)

	_, err = rt.RoundTrip(req.WithContext(chain.WithRound(context.Background(), rd)))
	assert.That(t, err).Nil()
	assert.That(t, base.host).Equal("10.0.0.2:9200")
	assert.That(t, req.URL.Host).Equal("seed:9200")
}

// TestRoutedTransportPassthroughWithoutPeer pins the no-picker arm: with no
// peer staged the request keeps the URL the library chose (Cloud ID, no
// addressing configured).
func TestRoutedTransportPassthroughWithoutPeer(t *testing.T) {
	base := &captureRT{}
	rt := &routedTransport{base: base}

	req, err := http.NewRequest(http.MethodGet, "http://seed:9200/index/_search", nil)
	assert.That(t, err).Nil()

	_, err = rt.RoundTrip(req)
	assert.That(t, err).Nil()
	assert.That(t, base.host).Equal("seed:9200")
}

// TestPickerForStaticAddresses pins the static arm: configured URLs are
// reduced to the host:port the routing transport rewrites onto, since
// chain.Peer.Addr is what URL.Host becomes.
func TestPickerForStaticAddresses(t *testing.T) {
	cfg := Config{Addresses: []string{"http://127.0.0.1:9200", "https://10.0.0.2:9201"}}
	p, err := pickerFor(cfg, "elasticsearch:test", &outbound.Runtime{})
	assert.That(t, err).Nil()

	seen := map[string]bool{}
	for range len(cfg.Addresses) {
		peer, err := p.Pick(context.Background(), balancer.PickInfo{}, nil)
		assert.That(t, err).Nil()
		seen[peer.Addr] = true
	}
	assert.That(t, seen).Equal(map[string]bool{"127.0.0.1:9200": true, "10.0.0.2:9201": true})
}

// TestPickerForCloudIDLeavesSelectionToLibrary pins the empty-address arm: a
// Cloud ID client has no go-spring picker, so the library resolves its single
// endpoint itself.
func TestPickerForCloudIDLeavesSelectionToLibrary(t *testing.T) {
	p, err := pickerFor(Config{CloudID: "deployment"}, "elasticsearch:test", &outbound.Runtime{})
	assert.That(t, err).Nil()
	assert.That(t, p).Nil()
}

// TestProbeTransportRewritesOntoPickedPeer pins the raw probe's addressing
// seam: the probe picks its peer directly from the picker (never the governed
// executor) and dials the base pool with the request rewritten onto it.
func TestProbeTransportRewritesOntoPickedPeer(t *testing.T) {
	base := &captureRT{}
	p, err := pickerFor(Config{Addresses: []string{"http://10.0.0.2:9200"}}, "elasticsearch:test", &outbound.Runtime{})
	assert.That(t, err).Nil()
	rt := &probeTransport{base: base, picker: p}

	req, err := http.NewRequest(http.MethodGet, "http://seed:9200/", nil)
	assert.That(t, err).Nil()
	_, err = rt.RoundTrip(req)
	assert.That(t, err).Nil()
	assert.That(t, base.host).Equal("10.0.0.2:9200")
	assert.That(t, req.URL.Host).Equal("seed:9200")
}

// TestHealthCheckUsesRawClient pins that the probe reads the retained raw
// client, not the embedded governed one.
func TestHealthCheckUsesRawClient(t *testing.T) {
	base := &captureRT{}
	raw, err := elasticsearch.NewClient(newElasticsearchConfig(Config{Addresses: []string{"http://seed:9200"}}, base, false))
	assert.That(t, err).Nil()
	c := &Client{raw: raw}

	assert.Error(t, HealthCheck(context.Background(), c)).Nil()
	assert.That(t, base.host).Equal("seed:9200")
}
