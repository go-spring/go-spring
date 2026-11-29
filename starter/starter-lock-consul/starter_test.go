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

package StarterLockConsul

import (
	"testing"
	"time"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestBindByBackendClaimsConsulInstance pins the family contract on the
// consul Config: only entries whose backend is consul are bound (and thus
// validated), a foreign backend's incomplete block is skipped, and the
// instance keeps its plain name.
func TestBindByBackendClaimsConsulInstance(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.NewProperties(map[string]string{
		"spring.lock.jobs.backend": "consul",
		"spring.lock.jobs.address": "127.0.0.1:8500",
		"spring.lock.jobs.ttl":     "45s",
		// A foreign backend, deliberately incomplete: consul must skip it
		// entirely rather than fail on the missing address.
		"spring.lock.other.backend": "etcd",
		"spring.lock.other.ttl":     "10s",
	}))

	claims, err := conf.BindByBackend[Config](p, "${spring.lock}", "consul")
	assert.That(t, err).Nil()
	assert.Number(t, len(claims)).Equal(1)
	c := claims["jobs"]
	assert.String(t, c.Backend).Equal("consul")
	assert.String(t, c.Address).Equal("127.0.0.1:8500")
	assert.Number(t, int64(c.TTL)).Equal(int64(45 * time.Second))
}

// TestBindByBackendRequiresAddress pins the fail-fast half: a consul instance
// without an address fails the bind.
func TestBindByBackendRequiresAddress(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.NewProperties(map[string]string{
		"spring.lock.jobs.backend": "consul",
	}))
	_, err := conf.BindByBackend[Config](p, "${spring.lock}", "consul")
	assert.Error(t, err).Matches("address")
}
