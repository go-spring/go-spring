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

package StarterBatchRedis

import (
	"testing"

	"go-spring.org/cloud/experimental/batch"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/spring/gs"
)

// TestClaimedEntryRegistersRepository pins the wiring: an entry declaring
// backend=redis becomes a batch.JobRepository bean named "<impl>.<name>",
// reusing the named *gredis.Client bean.
func TestClaimedEntryRegistersRepository(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Provide(func() *gredis.Client { return &gredis.Client{} }).Name("cache")
		app.Property("spring.batch-repository.main.backend", "redis")
		app.Property("spring.batch-repository.main.client", "cache")
	}).RunTest(t, func(ts *struct {
		Repository batch.JobRepository `autowire:"redis.main"`
	}) {
		if ts.Repository == nil {
			t.Fatal(`expected a batch.JobRepository bean named "redis.main"`)
		}
	})
}

// TestOtherBackendEntryIsNotValidated pins the claim semantics: an entry whose
// `backend` names another implementation is not bound against this starter's
// schema, so even an entry this schema would reject (missing client) does not
// affect boot.
func TestOtherBackendEntryIsNotValidated(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.batch-repository.other.backend", "other")
	}).RunTest(t, func(ts *struct {
		Repository batch.JobRepository `autowire:"redis.other"`
	}) {
		if ts.Repository != nil {
			t.Fatalf("no entry claims this starter, got %T", ts.Repository)
		}
	})
}
