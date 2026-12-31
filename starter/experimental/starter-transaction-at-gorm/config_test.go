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

package StarterTransactionATGorm

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-spring.org/cloud/experimental/transaction/at"
	"go-spring.org/cloud/traffic"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// bindConfig binds a Config from flat dotted properties the way the container
// would bind ${spring.transaction.at}, so tests exercise the same value-tag
// defaults and validation production sees.
func bindConfig(t *testing.T, props map[string]any) (Config, error) {
	t.Helper()
	var c Config
	err := conf.Bind(flatten.MapProperties(props), &c)
	return c, err
}

// TestConfig_BindDefaults pins the zero-configuration shape: both beans on and
// a second-phase retry of 3 attempts at a fixed 100ms.
func TestConfig_BindDefaults(t *testing.T) {
	c, err := bindConfig(t, map[string]any{})
	assert.Error(t, err).Nil()

	assert.That(t, c.Enabled).True()
	assert.That(t, c.RecoverOnStart).True()
	assert.That(t, c.Retry.MaxRetries).Equal(3)
	assert.That(t, c.Retry.Interval).Equal(100 * time.Millisecond)
}

// TestConfig_BindRetry covers the two edges of the retry block: 0 retries turns
// them off, and a negative count is rejected at binding.
func TestConfig_BindRetry(t *testing.T) {
	c, err := bindConfig(t, map[string]any{"retry.max-retries": 0, "retry.interval": "250ms"})
	assert.Error(t, err).Nil()
	assert.That(t, c.Retry.MaxRetries).Equal(0)
	assert.That(t, c.Retry.Interval).Equal(250 * time.Millisecond)

	_, err = bindConfig(t, map[string]any{"retry.max-retries": -1})
	assert.Error(t, err).NotNil()
}

// TestNewCoordinator_AppliesRetry proves the bound retry block reaches the
// coordinator: a non-zero policy is what makes a branch's second phase retry.
// prop is the process traffic convention the container injects into
// newCoordinator; the retry executor stamps it on each attempt.
func prop() traffic.Propagator {
	return traffic.NewDefaultPropagator(traffic.DefaultBinding())
}

func TestNewCoordinator_AppliesRetry(t *testing.T) {
	c, err := bindConfig(t, map[string]any{"retry.max-retries": 5, "retry.interval": "1s"})
	assert.Error(t, err).Nil()

	coord := newCoordinator(context.Background(), c, &at.MemoryGlobalLock{}, nil, nil, prop())
	assert.That(t, coord.Retry).Equal(at.Retry{MaxRetries: 5, InitialInterval: time.Second})
}

// flakyBranch is a branch whose Commit fails for its first failures calls.
type flakyBranch struct {
	failures int
	calls    int
}

func (b *flakyBranch) ID() string { return "acct" }

func (b *flakyBranch) Commit(context.Context, string) error {
	b.calls++
	if b.calls <= b.failures {
		return errors.New("transient")
	}
	return nil
}

func (b *flakyBranch) Rollback(context.Context, string) error { return nil }

// TestNewCoordinator_DefaultRetryCoversTransientPhaseTwoFailure pins the
// behavior the default retry block buys: a second phase that fails twice and
// then succeeds is committed, with the fixed interval waited out between
// attempts. With retries configured off the same branch fails on its first
// attempt.
func TestNewCoordinator_DefaultRetryCoversTransientPhaseTwoFailure(t *testing.T) {
	ctx := context.Background()
	run := func(props map[string]any) (*flakyBranch, error, time.Duration) {
		c, err := bindConfig(t, props)
		assert.Error(t, err).Nil()
		coord := newCoordinator(ctx, c, &at.MemoryGlobalLock{}, nil, nil, prop())
		_, xid := coord.Begin(ctx)
		branch := &flakyBranch{failures: 2}
		assert.Error(t, coord.Register(ctx, xid, branch)).Nil()
		start := time.Now()
		err = coord.Commit(ctx, xid)
		return branch, err, time.Since(start)
	}

	branch, err, elapsed := run(map[string]any{})
	assert.Error(t, err).Nil()
	assert.That(t, branch.calls).Equal(3)
	assert.That(t, elapsed >= 150*time.Millisecond).True()

	branch, err, _ = run(map[string]any{"retry.max-retries": 0})
	assert.Error(t, err).NotNil()
	assert.That(t, branch.calls).Equal(1)
}
