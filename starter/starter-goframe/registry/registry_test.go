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

package registry

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/gogf/gf/v2/net/gsvc"

	"go-spring.org/stdlib/testing/assert"
)

// fakeService is a gsvc.Service with a name and endpoints, enough for Search.
type fakeService struct {
	name string
	eps  gsvc.Endpoints
}

func (s fakeService) Close() error                 { return nil }
func (s fakeService) GetName() string              { return s.name }
func (s fakeService) GetVersion() string           { return "" }
func (s fakeService) GetKey() string               { return s.name }
func (s fakeService) GetValue() string             { return "" }
func (s fakeService) GetPrefix() string            { return "" }
func (s fakeService) GetMetadata() gsvc.Metadata   { return nil }
func (s fakeService) GetEndpoints() gsvc.Endpoints { return s.eps }
func (s fakeService) Host() string                 { return "" }

// memoryRegistry is a gsvc.Registry holding services in a map.
type memoryRegistry struct {
	mu       sync.Mutex
	services map[string]gsvc.Service
	delay    time.Duration
}

func newMemoryRegistry() *memoryRegistry {
	return &memoryRegistry{services: map[string]gsvc.Service{}}
}

func (r *memoryRegistry) Register(_ context.Context, s gsvc.Service) (gsvc.Service, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.services[s.GetName()] = s
	return s, nil
}

func (r *memoryRegistry) Deregister(_ context.Context, s gsvc.Service) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.services, s.GetName())
	return nil
}

func (r *memoryRegistry) Search(ctx context.Context, in gsvc.SearchInput) ([]gsvc.Service, error) {
	if r.delay > 0 {
		time.Sleep(r.delay)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []gsvc.Service
	for _, s := range r.services {
		if s.GetName() == in.Name {
			out = append(out, s)
		}
	}
	return out, ctx.Err()
}

func (r *memoryRegistry) Watch(context.Context, string) (gsvc.Watcher, error) {
	return nil, nil
}

// deregisterSoon removes the service after a delay, on a timer.
func (r *memoryRegistry) deregisterSoon(name string, after time.Duration) {
	go func() {
		time.Sleep(after)
		_ = r.Deregister(context.Background(), gsvc.NewServiceWithName(name))
	}()
}

func withRegistry(t *testing.T) *memoryRegistry {
	t.Helper()
	r := newMemoryRegistry()
	gsvc.SetRegistry(r)
	return r
}

func TestEndpointCount(t *testing.T) {
	r := withRegistry(t)
	_, err := r.Register(context.Background(), gsvc.NewServiceWithName("a"))
	assert.That(t, err).Nil()
	_, _ = r.Register(context.Background(), fakeService{name: "b", eps: gsvc.NewEndpoints("127.0.0.1:1,127.0.0.1:2")})
	assert.That(t, EndpointCount("a")).Equal(0)
	assert.That(t, EndpointCount("b")).Equal(2)
	assert.That(t, EndpointCount("missing")).Equal(0)
}

func TestWaitRegisteredAndDeregistered(t *testing.T) {
	r := withRegistry(t)
	go func() {
		time.Sleep(80 * time.Millisecond)
		_, _ = r.Register(context.Background(), fakeService{name: "orders", eps: gsvc.NewEndpoints("127.0.0.1:1")})
	}()
	WaitRegistered("orders", 1, 2*time.Second)

	r.deregisterSoon("orders", 80*time.Millisecond)
	AssertDeregistered("orders")
	assert.That(t, EndpointCount("orders")).Equal(0)
}
