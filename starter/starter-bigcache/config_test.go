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
package StarterBigCache

import (
	"testing"
	"time"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// bind builds the properties of one entry from the keys given, so each case
// says only what it changes.
func bind(t *testing.T, keys map[string]any) (Config, error) {
	var c Config
	err := conf.Bind(flatten.MapProperties(keys), &c)
	return c, err
}

// TestBindRejectsNegativeKnobs: a negative life-window used to wrap in the
// driver's uint64 conversion, a negative clean-window used to be dropped, and
// the three int knobs used to fail inside bigcache.New. All fail at bind now,
// naming the key.
func TestBindRejectsNegativeKnobs(t *testing.T) {
	cases := []struct {
		key, field string
		bad        any
	}{
		{"life-window", "LifeWindow", "-1s"},
		{"clean-window", "CleanWindow", "-1s"},
		{"max-entries-in-window", "MaxEntriesInWindow", -1},
		{"max-entry-size", "MaxEntrySize", -1},
		{"hard-max-cache-size", "HardMaxCacheSize", -1},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			_, err := bind(t, map[string]any{tc.key: tc.bad})
			assert.Error(t, err).Matches("Config." + tc.field)
		})
	}
}

// TestBindAcceptsZeroes pins what 0 means per key: no cleaner, no memory cap,
// and the defaults elsewhere.
func TestBindAcceptsZeroes(t *testing.T) {
	c, err := bind(t, map[string]any{"clean-window": "0", "hard-max-cache-size": 0, "life-window": "0"})
	assert.That(t, err).Nil()
	assert.Number(t, c.CleanWindow).Equal(time.Duration(0))
	assert.Number(t, c.HardMaxCacheSize).Equal(0)
	assert.Number(t, c.LifeWindow).Equal(time.Duration(0))

	c, err = bind(t, map[string]any{})
	assert.That(t, err).Nil()
	assert.Number(t, c.Shards).Equal(1024)
	assert.Number(t, c.LifeWindow).Equal(10 * time.Minute)
}
