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

// Package registry lets a goframe example's smoke test observe service
// registration the way the framework does: through gsvc's registry, whatever
// implementation the application installed — etcd, consul, or an in-memory one
// in a test.
package registry

import (
	"context"
	"fmt"
	"time"

	"github.com/gogf/gf/v2/net/gsvc"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
)

// searchTimeout bounds one registry lookup; a registry that does not answer
// in time is treated as failing the smoke test.
const searchTimeout = time.Second

// EndpointCount returns how many endpoints the registry lists under service's
// name, summed over its instances; a failed lookup ends the process.
func EndpointCount(service string) int {
	ctx, cancel := context.WithTimeout(log.RootFields(), searchTimeout)
	defer cancel()
	services, err := gsvc.GetRegistry().Search(ctx, gsvc.SearchInput{Name: service})
	if err != nil {
		smoke.Fail("search %q: %v", service, err)
	}
	count := 0
	for _, s := range services {
		count += len(s.GetEndpoints())
	}
	return count
}

// WaitRegistered blocks until the registry lists want endpoints for service
// and ends the process if it does not within timeout.
func WaitRegistered(service string, want int, timeout time.Duration) {
	smoke.Until(func() bool { return EndpointCount(service) == want }, timeout,
		fmt.Sprintf("registry to list %d endpoint(s) for %s", want, service))
	fmt.Printf("registry lists %d endpoint(s) for %s\n", EndpointCount(service), service)
}

// AssertDeregistered blocks briefly and ends the process if the registry
// still lists service after that — what a smoke test checks once the servers
// have stopped.
func AssertDeregistered(service string) {
	smoke.Until(func() bool { return EndpointCount(service) == 0 }, 5*time.Second,
		fmt.Sprintf("registry to stop listing %s after shutdown", service))
	fmt.Println("registry no longer lists", service)
}
