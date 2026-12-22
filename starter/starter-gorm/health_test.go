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

package gormcore

import (
	"context"
	"testing"
	"time"

	"go-spring.org/stdlib/testing/assert"
)

// TestGormHealth pins the indicator contract: the name joins prefix+instance,
// Probe delegates to the pool ping, and a broken backend surfaces as an
// error (DOWN) rather than a panic.
func TestGormHealth(t *testing.T) {
	ok, err := Open(Spec{Engine: "fake", Dialector: fakeDialector{}, Pool: PoolConfig{PingTimeout: time.Second}}, testCenter(t))
	assert.Error(t, err).Nil("open")
	defer func() { _ = ok.Destroy() }()

	ind := NewClientHealth("gorm:fake:", "main", ok)
	if ind.Name != "gorm:fake:main" {
		t.Fatalf("indicator name: want gorm:fake:main, got %s", ind.Name)
	}
	if err := ind.Probe(context.Background()); err != nil {
		t.Fatalf("healthy backend must check UP: %v", err)
	}

	// A dialector whose pool pings fine after open but whose ping fails later
	// (e.g. server gone away) is simulated by closing the pool.
	closed, err := Open(Spec{Engine: "fake", Dialector: fakeDialector{}, Pool: PoolConfig{PingTimeout: time.Second}}, testCenter(t))
	assert.Error(t, err).Nil("open")
	if err := closed.Destroy(); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	ind2 := NewClientHealth("gorm:fake:", "closed", closed)
	if err := ind2.Probe(context.Background()); err == nil {
		t.Fatal("closed pool must check DOWN")
	}

}
