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

package redis

import (
	"context"
	"errors"
	"fmt"

	"go-spring.org/cloud/cache"
)

type byteCache struct{ c *Client }

// NewByteCache wraps a family [Client] as a [cache.ByteCache] — the byte-level
// primitives over which a starter's cache driver layers a typed
// [cache.Cache] façade. The driver picks the client bean by beanID; call this
// directly only for ad-hoc use.
//
// Each GET/SET/DEL issues one command through the client's full chain —
// traced, metered, access-logged, resilience-guarded and addressed per round
// — with no extra wiring here. Each method honors its ctx (the span links to
// the caller's trace and a deadline can interrupt the op). A miss folds into
// [cache.ErrMiss], whatever the driver's native nil sentinel was.
func NewByteCache(c *Client) cache.ByteCache { return &byteCache{c} }

// GetBytes returns the raw bytes under key, or (nil, [cache.ErrMiss]) when the
// key is absent.
func (b *byteCache) GetBytes(ctx context.Context, key string) ([]byte, error) {
	reply, err := b.c.NewCommand("GET", key).WithKeyPos(0).Result(ctx)
	if errors.Is(err, ErrNil) {
		return nil, cache.ErrMiss
	}
	if err != nil {
		return nil, err
	}
	switch v := reply.(type) {
	case string: // a bare/test terminal may hand a bulk reply back as string
		return []byte(v), nil
	case []byte: // redigo hands the raw bulk bytes
		return v, nil
	default:
		return nil, fmt.Errorf("redis: GET %q: unexpected reply type %T", key, reply)
	}
}

// SetBytes stores the raw bytes under key for ttlSeconds, a whole number of
// seconds. A non-positive value means the entry does not expire.
func (b *byteCache) SetBytes(ctx context.Context, key string, val []byte, ttlSeconds int) error {
	args := []any{key, val}
	if ttlSeconds > 0 {
		args = append(args, "EX", ttlSeconds)
	}
	_, err := b.c.NewCommand("SET", args...).WithKeyPos(0).WithWriteKeyPos(0).Result(ctx)
	return err
}

// Delete removes key. Deleting an absent key is not an error.
func (b *byteCache) Delete(ctx context.Context, key string) error {
	_, err := b.c.NewCommand("DEL", key).WithKeyPos(0).Result(ctx)
	return err
}
