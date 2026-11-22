//go:build integration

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

// Integration tests for the Redis byte store, run against a real server:
//
//	go test -tags integration ./...
//
// REDIS_ADDR selects the server (default 127.0.0.1:6379). Every test uses a
// unique key prefix and cleans it up, so a shared server never leaks state.

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"go-spring.org/cloud/experimental/session"
)

func integrationRedisAddr() string {
	if addr := os.Getenv("REDIS_ADDR"); addr != "" {
		return addr
	}
	return "127.0.0.1:6379"
}

// dialIntegrationRedis connects to the real server and closes it on cleanup.
func dialIntegrationRedis(t *testing.T) *redis.Client {
	t.Helper()
	cli := redis.NewClient(&redis.Options{Addr: integrationRedisAddr()})
	t.Cleanup(func() { _ = cli.Close() })
	if err := cli.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("connect %s: %v", integrationRedisAddr(), err)
	}
	return cli
}

// uniquePrefix keeps runs from sharing keys, and removes them afterwards.
func uniquePrefix(t *testing.T, cli *redis.Client, tag string) string {
	t.Helper()
	prefix := fmt.Sprintf("it-%s-%d:", tag, time.Now().UnixNano())
	t.Cleanup(func() {
		ctx := context.Background()
		keys, err := cli.Keys(ctx, prefix+"*").Result()
		if err == nil && len(keys) > 0 {
			_ = cli.Del(ctx, keys...).Err()
		}
	})
	return prefix
}

func TestByteStoreGetSetDelete(t *testing.T) {
	cli := dialIntegrationRedis(t)
	bs := &redisByteStore{client: cli, prefix: uniquePrefix(t, cli, "crud")}
	ctx := context.Background()

	// A missing id is found=false and no error.
	if _, found, err := bs.Get(ctx, "nope"); err != nil || found {
		t.Fatalf("get missing: found=%v err=%v", found, err)
	}

	if err := bs.Set(ctx, "s1", []byte(`{"attributes":{"user":"alice"}}`), time.Minute); err != nil {
		t.Fatal(err)
	}
	data, found, err := bs.Get(ctx, "s1")
	if err != nil || !found {
		t.Fatalf("get s1: found=%v err=%v", found, err)
	}
	if string(data) != `{"attributes":{"user":"alice"}}` {
		t.Fatalf("roundtrip mismatch: %s", data)
	}
	if err := bs.Delete(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if _, found, _ = bs.Get(ctx, "s1"); found {
		t.Fatal("delete did not remove the key")
	}
	// Deleting an absent id is not an error.
	if err := bs.Delete(ctx, "s1"); err != nil {
		t.Fatalf("delete absent: %v", err)
	}
}

func TestByteStoreKeyPrefix(t *testing.T) {
	cli := dialIntegrationRedis(t)
	prefix := uniquePrefix(t, cli, "appA")
	bs := &redisByteStore{client: cli, prefix: prefix}
	ctx := context.Background()
	id := fmt.Sprintf("s1-%d", time.Now().UnixNano())

	if err := bs.Set(ctx, id, []byte("v"), 0); err != nil {
		t.Fatal(err)
	}
	if n, err := cli.Exists(ctx, prefix+id).Result(); err != nil || n != 1 {
		t.Fatalf("expected prefixed key in redis, exists=%d err=%v", n, err)
	}
	if n, err := cli.Exists(ctx, id).Result(); err != nil || n != 0 {
		t.Fatalf("unprefixed key should not exist, exists=%d err=%v", n, err)
	}
}

func TestByteStoreTTL(t *testing.T) {
	cli := dialIntegrationRedis(t)
	prefix := uniquePrefix(t, cli, "ttl")
	bs := &redisByteStore{client: cli, prefix: prefix}
	ctx := context.Background()

	// A positive ttl becomes the Redis key TTL: expiry is enforced by Redis.
	if err := bs.Set(ctx, "expiring", []byte("v"), 300*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	ttl, err := cli.PTTL(ctx, prefix+"expiring").Result()
	if err != nil || ttl <= 0 || ttl > time.Second {
		t.Fatalf("ttl = %v, err=%v; want (0, 1s]", ttl, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		n, err := cli.Exists(ctx, prefix+"expiring").Result()
		if err != nil {
			t.Fatalf("exists: %v", err)
		}
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("key should have expired")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// A non-positive ttl means no expiry.
	if err := bs.Set(ctx, "forever", []byte("v"), 0); err != nil {
		t.Fatal(err)
	}
	if err := bs.Set(ctx, "negative", []byte("v"), -time.Second); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	for _, id := range []string{"forever", "negative"} {
		if n, err := cli.Exists(ctx, prefix+id).Result(); err != nil || n != 1 {
			t.Fatalf("%s: non-positive ttl should map to no expiry, exists=%d err=%v", id, n, err)
		}
	}
}

func TestStoreLiftsToSessionStore(t *testing.T) {
	cli := dialIntegrationRedis(t)
	bs := &redisByteStore{client: cli, prefix: uniquePrefix(t, cli, "lift")}
	// The exported Store lifts the ByteStore via session.FromByteStore, so the
	// full SessionStore contract (Load/Save/Delete with JSON encoding) is
	// inherited from the shared serialization path.
	store := &Store{SessionStore: session.FromByteStore(bs)}
	var _ session.SessionStore = store
}
