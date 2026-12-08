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

package ratelimit

import (
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

// repeatingProvider exports one algorithm more than once. Only two providers
// owning the same algorithm is a collision.
type repeatingProvider struct{ algorithms []string }

func (p repeatingProvider) Algorithms() []string { return p.algorithms }

func (repeatingProvider) New(string, string) (Limiter, error) { return &tokenBucket{}, nil }

func (repeatingProvider) Validate(string, Policy) error { return nil }

func TestFactoryToleratesOneProvidersRepeats(t *testing.T) {
	f, err := NewFactory([]Provider{repeatingProvider{algorithms: []string{TokenBucketAlgorithm, TokenBucketAlgorithm}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.NewLimiter(TokenBucketAlgorithm, "svc")
	assert.Error(t, err).Nil()
}

func TestFactoryRejectsTwoProvidersOwningOneAlgorithm(t *testing.T) {
	_, err := NewFactory([]Provider{
		NewLocalProvider(),
		repeatingProvider{algorithms: []string{TokenBucketAlgorithm}},
	})
	assert.Error(t, err).NotNil()
	assert.That(t, err.Error() == `ratelimit: algorithm "token-bucket" exported by two providers`).True()
}

// TestCreateRejectsUnknownAlgorithm pins that an unregistered or empty name is
// an error, not a silent default.
func TestCreateRejectsUnknownAlgorithm(t *testing.T) {
	f, err := NewFactory([]Provider{NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.NewLimiter("no-such-algorithm", "svc")
	assert.Error(t, err).NotNil()
	_, err = f.NewLimiter("", "svc")
	assert.Error(t, err).NotNil()
}

// TestLocalProviderExportsEveryAlgorithm pins the process-local provider's set:
// it answers all three algorithms and builds each of them.
func TestLocalProviderExportsEveryAlgorithm(t *testing.T) {
	f := NewLocalProvider()
	assert.That(t, len(f.Algorithms())).Equal(3)
	for _, name := range f.Algorithms() {
		l, err := f.New(name, "svc")
		assert.Error(t, err).Nil()
		assert.That(t, l != nil).True()
	}
}

// TestFactoryValidateRoutesToTheProvider pins the document-boundary check: an
// unknown algorithm is the factory's own error, and a known one is the
// provider's call.
func TestFactoryValidateRoutesToTheProvider(t *testing.T) {
	f, err := NewFactory([]Provider{NewLocalProvider()})
	assert.That(t, err).Nil()
	assert.Error(t, f.Validate(TokenBucketAlgorithm, Policy{RateLimit: 1})).Nil()
	assert.Error(t, f.Validate("no-such-algorithm", Policy{})).NotNil()
}
