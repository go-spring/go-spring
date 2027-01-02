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

// Package main is starter-elasticsearch's discovery example: the client
// resolves its node addresses through a discovery backend instead of a
// configured address, and follows a backend address republish without a restart.
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterElasticsearch "go-spring.org/starter-elasticsearch"
)

type Service struct {
	ES *StarterElasticsearch.Client `autowire:"disc"`
}

func main() {
	gs.Provide(&Service{})

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Service *Service             `autowire:""`
	Disco   *switchableDiscovery `autowire:"default"`
}) {
	discoveryRoundTrip(ctx, ts.Service.ES)
	discoverySwitch(ctx, ts.Disco, ts.Service.ES)
}

// discoveryRoundTrip proves the discovery backend resolved es-cluster.
func discoveryRoundTrip(ctx context.Context, es *StarterElasticsearch.Client) {
	if err := StarterElasticsearch.HealthCheck(ctx, es); err != nil {
		smoke.Fail("discovery HealthCheck: %v", err)
	}
	fmt.Println("discovery: elasticsearch resolved via backend -> cluster reachable")
}

// discoverySwitch proves the running client follows the naming service: the
// discovery backend republishes the service's addresses (the emergency
// "switch the whole cluster" move) and the very next call reaches the new
// endpoint, with no restart and no new client. The second endpoint is a local
// fake that answers like Elasticsearch and counts hits, so the assertion is
// about WHERE the request went, not just that it succeeded — a failed switch
// would be caught as "still hitting the old endpoint".
func discoverySwitch(ctx context.Context, disco *switchableDiscovery, es *StarterElasticsearch.Client) {
	const realEndpoint = "127.0.0.1:9200"

	var hits atomic.Int64
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		// go-elasticsearch v8 rejects responses without this marker.
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"name":"fake","version":{"number":"8.13.0"}}`)
	}))
	defer fake.Close()
	fakeAddr := strings.TrimPrefix(fake.URL, "http://")

	if err := StarterElasticsearch.HealthCheck(ctx, es); err != nil {
		smoke.Fail("discovery switch baseline: %v", err)
	}
	if n := hits.Load(); n != 0 {
		smoke.Fail("fake endpoint hit before the switch: %d", n)
	}

	disco.set(discovery.Endpoint{Addr: fakeAddr, Healthy: true, Weight: 1})
	if err := StarterElasticsearch.HealthCheck(ctx, es); err != nil {
		smoke.Fail("discovery switch to fake endpoint: %v", err)
	}
	if n := hits.Load(); n == 0 {
		smoke.Fail("address republish not followed: request still went to the old endpoint")
	}

	disco.set(discovery.Endpoint{Addr: realEndpoint, Healthy: true, Weight: 1})
	before := hits.Load()
	if err := StarterElasticsearch.HealthCheck(ctx, es); err != nil {
		smoke.Fail("discovery switch back to real cluster: %v", err)
	}
	if n := hits.Load(); n != before {
		smoke.Fail("switch back not followed: request still went to the fake endpoint")
	}
	fmt.Printf("discovery switch: endpoint republished %s -> %s -> %s, client followed live\n",
		realEndpoint, fakeAddr, realEndpoint)
}
