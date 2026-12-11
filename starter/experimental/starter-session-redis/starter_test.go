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

package StarterSessionRedis

import (
	"testing"

	"go-spring.org/cloud/experimental/session"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/spring/gs"
)

// TestStoreLiftsToSessionStore pins the contract without a real backend: the
// exported Store is itself a session.SessionStore, and newStore wraps it with
// session.FromByteStore over the client-backed ByteStore. Construction must not
// touch the client, so a nil client is enough for this wiring-only assertion.
func TestStoreLiftsToSessionStore(t *testing.T) {
	var _ session.SessionStore = (*Store)(nil)

	store := newStore(Config{KeyPrefix: "unit:"}, nil)
	if store == nil || store.SessionStore == nil {
		t.Fatal("newStore must lift a non-nil session.SessionStore")
	}
}

// TestEntryRegistersStore pins the wiring: an entry becomes a
// session.SessionStore bean named by its instance, reusing the named
// *gredis.Client bean.
func TestEntryRegistersStore(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Provide(func() *gredis.Client { return &gredis.Client{} }).Name("cache")
		app.Property("spring.session.web.backend", "redis")
		app.Property("spring.session.web.client", "cache")
	}).RunTest(t, func(ts *struct {
		Store session.SessionStore `autowire:"web"`
	}) {
		if ts.Store == nil {
			t.Fatal(`expected a session.SessionStore bean named "web"`)
		}
	})
}
