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
	"context"
	"errors"
	"time"

	"go-spring.org/cloud/experimental/session"
	gredis "go-spring.org/cloud/redis"
)

// store is a Redis-backed [session.SessionStore]. It embeds the interface value
// produced by [session.FromByteStore] over a [redisByteStore], so the registered
// bean has a concrete type while all session (de)serialization stays in the
// stdlib. It adds nothing to the interface, so it stays unexported: applications
// inject the bean as a session.SessionStore.
type store struct {
	session.SessionStore
}

// newStore builds a store over an already-constructed family *gredis.Client. The
// client's lifecycle (Ping, Close, ...) is owned by the redis starter; this
// store never closes it, hence no destroy hook.
func newStore(c Config, client *gredis.Client) *store {
	bs := &redisByteStore{client: client, prefix: c.KeyPrefix}
	return &store{SessionStore: session.FromByteStore(bs)}
}

// redisByteStore implements [session.ByteStore] on the family client. Sessions are
// stored as opaque JSON bytes (produced by session.FromByteStore) under the
// prefixed id, with the idle timeout applied as the Redis key TTL — so expiry and
// sliding renewal are enforced by Redis itself.
type redisByteStore struct {
	client *gredis.Client
	prefix string
}

func (s *redisByteStore) key(id string) string { return s.prefix + id }

func (s *redisByteStore) Get(ctx context.Context, id string) ([]byte, bool, error) {
	b, err := s.client.Get(ctx, s.key(id)).Result()
	if errors.Is(err, gredis.ErrNil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return []byte(b), true, nil
}

func (s *redisByteStore) Set(ctx context.Context, id string, data []byte, ttl time.Duration) error {
	// A non-positive ttl means "no expiry": the PX leg is omitted entirely.
	cmd := *s.client.Set(ctx, s.key(id), data)
	if ttl > 0 {
		cmd = cmd.Px(ttl.Milliseconds())
	}
	_, err := cmd.Result()
	return err
}

func (s *redisByteStore) Delete(ctx context.Context, id string) error {
	_, err := s.client.Del(ctx, s.key(id)).Result()
	return err
}

// Ensure interface compliance at compile time.
var _ session.ByteStore = (*redisByteStore)(nil)
