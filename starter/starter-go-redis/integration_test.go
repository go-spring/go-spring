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

package StarterGoRedis

// Integration tests for the load-test isolation recipe, run against a real
// Redis (7.0+ for EXPIRE ... LT):
//
//	go test -tags integration -run 'TestExpireLT|TestIsolation'
//
// REDIS_ADDR selects the server (default 127.0.0.1:6379). CI starts one.

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/ratelimit"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"

	gredis "go-spring.org/cloud/redis"
)

// itRuntime builds the minimal governance runtime the integration client
// derives its executor from.
func itRuntime(t *testing.T) *governance.Runtime {
	t.Helper()
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	res, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	return &governance.Runtime{
		Resilience:  res,
		ClientFault: clientfault.NewManager(),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
}

func redisAddr() string {
	if addr := os.Getenv("REDIS_ADDR"); addr != "" {
		return addr
	}
	return "127.0.0.1:6379"
}

// assertTTL fails unless key's remaining TTL sits in (want-10s, want].
func assertTTL(t *testing.T, ctx context.Context, rdb *redis.Client, key string, want time.Duration) {
	t.Helper()
	ttl, err := rdb.TTL(ctx, key).Result()
	if err != nil {
		t.Fatalf("%s: TTL: %v", key, err)
	}
	if ttl <= 0 || ttl > want || ttl < want-10*time.Second {
		t.Fatalf("%s: TTL = %v, want ~%v", key, ttl, want)
	}
}

// TestExpireLTCapsAtCeiling validates the primitive the recipe is built on:
// EXPIRE key N LT means min(existing, N) — a persistent key is capped, a longer
// TTL is shortened, and a shorter one is left alone.
func TestExpireLTCapsAtCeiling(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: redisAddr()})
	t.Cleanup(func() { rdb.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("connect %s: %v", redisAddr(), err)
	}

	const capSeconds = int64(4 * 3600)
	capTTL := time.Duration(capSeconds) * time.Second
	keys := make([]string, 0, 3)
	t.Cleanup(func() { rdb.Del(context.Background(), keys...) })

	unique := func(name string) string {
		k := "gs:it:expire-lt:" + name + ":" + time.Now().Format("150405.000000000")
		keys = append(keys, k)
		return k
	}

	expireLT := func(k string) int64 {
		t.Helper()
		n, err := rdb.Do(ctx, "EXPIRE", k, capSeconds, "LT").Int64()
		if err != nil {
			t.Fatalf("EXPIRE ... LT: %v", err)
		}
		return n
	}

	t.Run("persistent key is capped", func(t *testing.T) {
		k := unique("persistent")
		if err := rdb.Set(ctx, k, "v", 0).Err(); err != nil {
			t.Fatal(err)
		}
		if n := expireLT(k); n != 1 {
			t.Fatalf("EXPIRE ... LT = %d, want 1 (infinite -> cap)", n)
		}
		assertTTL(t, ctx, rdb, k, capTTL)
	})

	t.Run("shorter TTL is left alone", func(t *testing.T) {
		k := unique("short")
		if err := rdb.Set(ctx, k, "v", 60*time.Second).Err(); err != nil {
			t.Fatal(err)
		}
		if n := expireLT(k); n != 0 {
			t.Fatalf("EXPIRE ... LT = %d, want 0 (60s < cap)", n)
		}
		assertTTL(t, ctx, rdb, k, 60*time.Second)
	})

	t.Run("longer TTL is shortened", func(t *testing.T) {
		k := unique("long")
		if err := rdb.Set(ctx, k, "v", 10*time.Hour).Err(); err != nil {
			t.Fatal(err)
		}
		if n := expireLT(k); n != 1 {
			t.Fatalf("EXPIRE ... LT = %d, want 1 (10h -> cap)", n)
		}
		assertTTL(t, ctx, rdb, k, capTTL)
	})
}

// TestIsolationInterceptorAgainstRedis runs the full recipe — a real
// gredis.Client over go-redis, the example interceptor, a real server — and
// checks it end to end: keys are prefixed (the unprefixed key never exists) and
// writes are capped at four hours, while a shorter declared TTL is preserved
// and a read-only source key is not touched.
func TestIsolationInterceptorAgainstRedis(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: redisAddr()})
	term := &terminal{raw: rdb}
	c := gredis.NewClient(itRuntime(t), gredis.ClientConfig{System: "redis", Service: "it"}, term)
	defer c.Close()

	ctx := context.Background()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("connect %s: %v", redisAddr(), err)
	}

	const capSeconds = int64(4 * 3600)
	capTTL := time.Duration(capSeconds) * time.Second
	prefix := "gs:it:iso:" + time.Now().Format("150405.000000000") + ":"
	defer func() {
		if keys, err := rdb.Keys(context.Background(), prefix+"*").Result(); err == nil && len(keys) > 0 {
			rdb.Del(context.Background(), keys...)
		}
	}()

	// The recipe under test: prefix every key, then cap each write's TTL.
	c.Use(func(next gredis.CommandHandler) gredis.CommandHandler {
		return func(ctx context.Context, b *gredis.CmdBase) error {
			for _, i := range b.KeyPos() {
				b.SetArg(i, prefix+b.Args()[i].(string))
			}
			if err := next(ctx, b); err != nil {
				return err
			}
			for _, i := range b.WriteKeyPos() {
				// The side command rides the governed path and declares no
				// key positions, so the prefix layer above skips it.
				if _, err := c.NewCommand("EXPIRE", b.Args()[i], capSeconds, "LT").Result(ctx); err != nil {
					return err
				}
			}
			return nil
		}
	})

	// A persistent write is capped, and the unprefixed key never existed.
	if _, err := c.Set(ctx, "persist", "v").Result(); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if n, _ := rdb.Exists(ctx, prefix+"persist").Result(); n != 1 {
		t.Fatalf("prefixed key missing (isolation not applied)")
	}
	if n, _ := rdb.Exists(ctx, "persist").Result(); n != 0 {
		t.Fatalf("unprefixed key exists: isolation leaked")
	}
	assertTTL(t, ctx, rdb, prefix+"persist", capTTL)

	// A shorter declared TTL is preserved.
	if _, err := c.Set(ctx, "short", "v").Ex(60).Result(); err != nil {
		t.Fatalf("Set EX 60: %v", err)
	}
	assertTTL(t, ctx, rdb, prefix+"short", 60*time.Second)

	// A longer declared TTL is capped.
	if _, err := c.Set(ctx, "long", "v").Ex(36000).Result(); err != nil {
		t.Fatalf("Set EX 36000: %v", err)
	}
	assertTTL(t, ctx, rdb, prefix+"long", capTTL)

	// A dest-only write caps the destination, not its read-only source: the
	// source is created out of band with a short TTL and must keep it.
	src := prefix + "src"
	if err := rdb.SAdd(ctx, src, "m").Err(); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Expire(ctx, src, 60*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SInterStore(ctx, "dest", "src").Result(); err != nil {
		t.Fatalf("SInterStore: %v", err)
	}
	assertTTL(t, ctx, rdb, prefix+"dest", capTTL)
	assertTTL(t, ctx, rdb, src, 60*time.Second)
}

// TestIsolationPipelineAgainstRedis is the batch-path counterpart: a pipeline
// is ONE round trip, so the recipe is a BatchInterceptor that prefixes every
// queued command before the batch and caps each write afterwards. It checks
// the same end-to-end facts against a real server.
func TestIsolationPipelineAgainstRedis(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: redisAddr()})
	term := &terminal{raw: rdb}
	c := gredis.NewClient(itRuntime(t), gredis.ClientConfig{System: "redis", Service: "it"}, term)
	defer c.Close()

	ctx := context.Background()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("connect %s: %v", redisAddr(), err)
	}

	const capSeconds = int64(4 * 3600)
	capTTL := time.Duration(capSeconds) * time.Second
	prefix := "gs:it:pipe:" + time.Now().Format("150405.000000000") + ":"
	defer func() {
		if keys, err := rdb.Keys(context.Background(), prefix+"*").Result(); err == nil && len(keys) > 0 {
			rdb.Del(context.Background(), keys...)
		}
	}()

	c.UseBatch(func(next gredis.BatchHandler) gredis.BatchHandler {
		return func(ctx context.Context, cmds []*gredis.CmdBase) error {
			for _, b := range cmds {
				for _, i := range b.KeyPos() {
					b.SetArg(i, prefix+b.Args()[i].(string))
				}
			}
			if err := next(ctx, cmds); err != nil {
				return err
			}
			for _, b := range cmds {
				for _, i := range b.WriteKeyPos() {
					if _, err := c.NewCommand("EXPIRE", b.Args()[i], capSeconds, "LT").Result(ctx); err != nil {
						return err
					}
				}
			}
			return nil
		}
	})

	pl := c.Pipeline()
	set := pl.Set(ctx, "persist", "v")
	short := pl.Set(ctx, "short", "v").Ex(60)
	get := pl.Get(ctx, "persist")
	if err := pl.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if _, err := set.Result(); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, err := short.Result(); err != nil {
		t.Fatalf("Set EX 60: %v", err)
	}
	if v, err := get.Result(); err != nil || v != "v" {
		t.Fatalf("Get = %q, %v; want v", v, err)
	}

	// Isolation: prefixed keys exist, unprefixed do not.
	for _, k := range []string{"persist", "short"} {
		if n, _ := rdb.Exists(ctx, prefix+k).Result(); n != 1 {
			t.Fatalf("prefixed key %q missing", k)
		}
		if n, _ := rdb.Exists(ctx, k).Result(); n != 0 {
			t.Fatalf("unprefixed key %q leaked", k)
		}
	}
	assertTTL(t, ctx, rdb, prefix+"persist", capTTL)
	assertTTL(t, ctx, rdb, prefix+"short", 60*time.Second) // its own EX 60 survives
}

// TestPipelineMissAgainstRedis pins the batch path's miss handling: a miss in
// a pipeline is a nil reply in its own slot, not a batch failure, and it must
// not keep the other slots from being filled. go-redis's Pipelined reports the
// miss itself as redis.Nil, so an early return there would leave every slot
// unanswered while Flush still looked successful.
func TestPipelineMissAgainstRedis(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: redisAddr()})
	term := &terminal{raw: rdb}
	c := gredis.NewClient(itRuntime(t), gredis.ClientConfig{System: "redis", Service: "it"}, term)
	defer c.Close()

	ctx := context.Background()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatalf("connect %s: %v", redisAddr(), err)
	}

	hitKey := "gs:it:miss:" + time.Now().Format("150405.000000000")
	defer func() { _ = rdb.Del(context.Background(), hitKey).Err() }()

	pl := c.Pipeline()
	set := pl.Set(ctx, hitKey, "v")
	miss := pl.Get(ctx, hitKey+"-absent")
	if err := pl.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if _, err := set.Result(); err != nil {
		t.Fatalf("Set result: %v", err)
	}
	if v, err := miss.Result(); err != nil || v != "" {
		t.Fatalf("miss = %q, %v; want \"\" (nil reply), nil", v, err)
	}
}
