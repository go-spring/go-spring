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

package cache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/testing/assert"
)

// fakeByteCache is an in-memory ByteCache that records the last TTL it was
// given and can fail reads or writes on demand.
type fakeByteCache struct {
	mu     sync.Mutex
	data   map[string][]byte
	ttl    map[string]int
	getErr error
	setErr error
}

func newFakeByteCache() *fakeByteCache {
	return &fakeByteCache{data: make(map[string][]byte), ttl: make(map[string]int)}
}

func (f *fakeByteCache) GetBytes(_ context.Context, key string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	b, ok := f.data[key]
	if !ok {
		return nil, ErrMiss
	}
	return b, nil
}

func (f *fakeByteCache) SetBytes(_ context.Context, key string, val []byte, ttlSeconds int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.setErr != nil {
		return f.setErr
	}
	f.data[key] = val
	f.ttl[key] = ttlSeconds
	return nil
}

func (f *fakeByteCache) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.data, key)
	return nil
}

type order struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func newCache(t *testing.T, bc ByteCache) *Cache {
	t.Helper()
	c, err := New(bc)
	assert.That(t, err).Nil()
	return c
}

func TestLoadMissLoadsStoresAndReturns(t *testing.T) {
	bc := newFakeByteCache()
	c := newCache(t, bc)
	loads := 0

	v, err := Load(context.Background(), c, "order:42", 300, func(context.Context) (order, error) {
		loads++
		return order{ID: 42, Name: "answer"}, nil
	})
	assert.That(t, err).Nil()
	assert.That(t, v).Equal(order{ID: 42, Name: "answer"})
	assert.That(t, loads).Equal(1)

	// The miss wrote the value with the caller's TTL.
	bc.mu.Lock()
	assert.That(t, bc.ttl["order:42"]).Equal(300)
	bc.mu.Unlock()

	// The second read is a hit: load is not called again.
	v, err = Load(context.Background(), c, "order:42", 300, func(context.Context) (order, error) {
		loads++
		return order{}, nil
	})
	assert.That(t, err).Nil()
	assert.That(t, v).Equal(order{ID: 42, Name: "answer"})
	assert.That(t, loads).Equal(1)
}

func TestLoadBackendFailureSkipsLoad(t *testing.T) {
	bc := newFakeByteCache()
	bc.getErr = errutil.Explain(nil, "backend down")
	c := newCache(t, bc)
	called := false

	_, err := Load(context.Background(), c, "order:42", 300, func(context.Context) (order, error) {
		called = true
		return order{}, nil
	})
	assert.That(t, errors.Is(err, bc.getErr)).True()
	// Only a real miss falls through to the source of truth.
	assert.That(t, called).False()
}

func TestLoadLoadFailureWritesNothing(t *testing.T) {
	bc := newFakeByteCache()
	c := newCache(t, bc)
	boom := errutil.Explain(nil, "source down")
	loads := 0
	load := func(context.Context) (order, error) {
		loads++
		return order{}, boom
	}

	_, err := Load(context.Background(), c, "order:42", 300, load)
	assert.That(t, errors.Is(err, boom)).True()
	assert.That(t, len(bc.data)).Equal(0)

	// No negative caching: the next call retries the load.
	_, err = Load(context.Background(), c, "order:42", 300, func(context.Context) (order, error) {
		loads++
		return order{ID: 1}, nil
	})
	assert.That(t, err).Nil()
	assert.That(t, loads).Equal(2)
}

func TestLoadCorruptEntryIsReloaded(t *testing.T) {
	bc := newFakeByteCache()
	bc.data["order:42"] = []byte("not json")
	c := newCache(t, bc)
	loads := 0

	// One corrupt entry must not fail every read of the key: it is treated as
	// a miss, evicted and refilled from the source.
	v, err := Load(context.Background(), c, "order:42", 300, func(context.Context) (order, error) {
		loads++
		return order{ID: 42}, nil
	})
	assert.That(t, err).Nil()
	assert.That(t, v).Equal(order{ID: 42})
	assert.That(t, loads).Equal(1)

	bc.mu.Lock()
	assert.That(t, string(bc.data["order:42"]) != "not json").True()
	bc.mu.Unlock()
}

func TestLoadStoreFailureStillReturnsValue(t *testing.T) {
	bc := newFakeByteCache()
	bc.setErr = errutil.Explain(nil, "cache write failed")
	c := newCache(t, bc)
	loads := 0
	load := func(context.Context) (order, error) {
		loads++
		return order{ID: 42, Name: "answer"}, nil
	}

	// The source answered, so a cache write failure must not fail the read.
	v, err := Load(context.Background(), c, "order:42", 300, load)
	assert.That(t, err).Nil()
	assert.That(t, v).Equal(order{ID: 42, Name: "answer"})

	// Nothing was stored, so the next read loads again rather than serving a
	// phantom hit.
	v, err = Load(context.Background(), c, "order:42", 300, load)
	assert.That(t, err).Nil()
	assert.That(t, v).Equal(order{ID: 42, Name: "answer"})
	assert.That(t, loads).Equal(2)
}

func TestLoadCoalescesConcurrentMisses(t *testing.T) {
	bc := newFakeByteCache()
	c := newCache(t, bc)
	var loads atomic.Int32

	const n = 16
	start := make(chan struct{})
	results := make([]order, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = Load(context.Background(), c, "order:7", 60, func(context.Context) (order, error) {
				loads.Add(1)
				time.Sleep(20 * time.Millisecond)
				return order{ID: 7, Name: "shared"}, nil
			})
		}(i)
	}
	close(start)
	wg.Wait()

	// One in-flight load serves all concurrent callers.
	assert.That(t, loads.Load()).Equal(int32(1))
	for i := range n {
		assert.That(t, errs[i]).Nil()
		assert.That(t, results[i]).Equal(order{ID: 7, Name: "shared"})
	}
}

func TestLoadCoalescesPerKey(t *testing.T) {
	bc := newFakeByteCache()
	c := newCache(t, bc)
	var loads atomic.Int32

	const n = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			key := "order:even"
			if i%2 == 1 {
				key = "order:odd"
			}
			_, err := Load(context.Background(), c, key, 60, func(context.Context) (order, error) {
				loads.Add(1)
				time.Sleep(20 * time.Millisecond)
				return order{ID: i}, nil
			})
			assert.That(t, err).Nil()
		}(i)
	}
	close(start)
	wg.Wait()

	// Two keys, two flights — coalescing is per key, not per Loader.
	assert.That(t, loads.Load()).Equal(int32(2))
}

func TestLoadPerCallCodec(t *testing.T) {
	bc := newFakeByteCache()
	c := newCache(t, bc)
	loads := 0

	// A codec that prefixes the payload proves the per-call option reaches
	// both the write on a miss and the read on a hit.
	v, err := Load(context.Background(), c, "order:1", 60, func(context.Context) (order, error) {
		loads++
		return order{ID: 1, Name: "n"}, nil
	}, WithCodec(prefixCodec{}))
	assert.That(t, err).Nil()
	assert.That(t, v).Equal(order{ID: 1, Name: "n"})

	bc.mu.Lock()
	raw := string(bc.data["order:1"])
	bc.mu.Unlock()
	assert.That(t, len(raw) > 0 && raw[0] == 'X').True()

	v, err = Load(context.Background(), c, "order:1", 60, func(context.Context) (order, error) {
		loads++
		return order{}, nil
	}, WithCodec(prefixCodec{}))
	assert.That(t, err).Nil()
	assert.That(t, v).Equal(order{ID: 1, Name: "n"})
	assert.That(t, loads).Equal(1)
}

// prefixCodec writes a marker byte before JSON; Unmarshal skips it.
type prefixCodec struct{}

func (prefixCodec) Marshal(v any) ([]byte, error) {
	b, err := JSONCodec{}.Marshal(v)
	if err != nil {
		return nil, err
	}
	return append([]byte{'X'}, b...), nil
}

func (prefixCodec) Unmarshal(data []byte, v any) error {
	if len(data) == 0 || data[0] != 'X' {
		return errutil.Explain(nil, "prefix codec: missing marker")
	}
	return JSONCodec{}.Unmarshal(data[1:], v)
}

func TestLoadRequiresConstructedCache(t *testing.T) {
	_, err := Load[order](context.Background(), nil, "order:1", 60, func(context.Context) (order, error) {
		return order{}, nil
	})
	assert.That(t, err).NotNil()

	// A Cache assembled without New has no flight state.
	_, err = Load[order](context.Background(), &Cache{ByteCache: newFakeByteCache()}, "order:1", 60, func(context.Context) (order, error) {
		return order{}, nil
	})
	assert.That(t, err).NotNil()
}
