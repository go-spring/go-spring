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
package main

import (
	"context"
	"sync"

	"go-spring.org/cloud/discovery"
	"go-spring.org/spring/gs"
)

// switchableDiscovery stands in for a company's discovery adapter so the smoke
// can switch the governed client between the real Elasticsearch and a listener
// that never answers (see main.go).
type switchableDiscovery struct {
	mu  sync.Mutex
	eps []discovery.Endpoint
}

func (d *switchableDiscovery) set(eps ...discovery.Endpoint) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.eps = eps
}

func (d *switchableDiscovery) Resolve(context.Context, string) ([]discovery.Endpoint, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]discovery.Endpoint(nil), d.eps...), nil
}

var discoveryBackend = &switchableDiscovery{
	eps: []discovery.Endpoint{{Addr: "127.0.0.1:9200", Healthy: true, Weight: 1}},
}

func init() {
	gs.Provide(func() (discovery.Discovery, error) {
		return discoveryBackend, nil
	}).Name("default")
}
