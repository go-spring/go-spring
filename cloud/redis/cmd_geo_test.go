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
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

// TestGeoAdd pins the flags spliced before the lon/lat/member triples.
func TestGeoAdd(t *testing.T) {
	term := &replyTerm{reply: int64(1)}
	_, err := newTypedClient(term).GeoAdd(context.Background(), "k").
		Nx().Ch().Add(GeoMember{Lon: 13.36, Lat: 38.11, Member: "Palermo"}).Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{
		"GEOADD", "k", "NX", "CH", 13.36, 38.11, "Palermo",
	})
}

// TestGeoPos pins the nullable position pairs.
func TestGeoPos(t *testing.T) {
	term := &replyTerm{reply: []any{[]any{"13.36", "38.11"}, nil}}
	positions, err := newTypedClient(term).GeoPos(context.Background(), "k", "Palermo", "missing").Result()
	assert.Error(t, err).Nil()
	assert.That(t, len(positions)).Equal(2)
	assert.That(t, *positions[0]).Equal(GeoPos{Lon: 13.36, Lat: 38.11})
	assert.That(t, positions[1] == nil).True()
}

// TestGeoHash pins the Geohash string list.
func TestGeoHash(t *testing.T) {
	term := &replyTerm{reply: []any{"sqc8b49rny0"}}
	hashes, err := newTypedClient(term).GeoHash(context.Background(), "k", "Palermo").Result()
	assert.Error(t, err).Nil()
	assert.That(t, hashes).Equal([]string{"sqc8b49rny0"})
	assert.Slice(t, term.argv[0]).Equal([]any{"GEOHASH", "k", "Palermo"})
}

// TestGeoDist pins the optional unit node.
func TestGeoDist(t *testing.T) {
	term := &replyTerm{reply: "166.27"}
	d, err := newTypedClient(term).GeoDist(context.Background(), "k", "a", "b").Km().Result()
	assert.Error(t, err).Nil()
	assert.That(t, d).Equal(166.27)
	assert.Slice(t, term.argv[0]).Equal([]any{"GEODIST", "k", "a", "b", "KM"})
}

// TestGeoSearch pins the FROM/BY/refinement node order.
func TestGeoSearch(t *testing.T) {
	term := &replyTerm{reply: []any{"a", "b"}}
	members, err := newTypedClient(term).GeoSearch(context.Background(), "k").
		FromLonLat(13.36, 38.11).ByRadius(200, Kilometers).Asc().Count(5).Result()
	assert.Error(t, err).Nil()
	assert.That(t, members).Equal([]string{"a", "b"})
	assert.Slice(t, term.argv[0]).Equal([]any{
		"GEOSEARCH", "k", "FROMLONLAT", 13.36, 38.11,
		"BYRADIUS", 200.0, "KM", "ASC", "COUNT", int64(5),
	})
}

// TestGeoSearchDetail pins the requested WITH* flags and the detailed reply.
func TestGeoSearchDetail(t *testing.T) {
	term := &replyTerm{reply: []any{[]any{"a", "1.5", "123", []any{"13.0", "38.0"}}}}
	locs, err := newTypedClient(term).GeoSearchDetail(context.Background(), "k").
		FromMember("a").ByBox(400, 400, Kilometers).Result()
	assert.Error(t, err).Nil()
	assert.That(t, locs).Equal([]GeoLocation{{Member: "a", Dist: 1.5, Hash: 123, Lon: 13, Lat: 38}})
	assert.Slice(t, term.argv[0]).Equal([]any{
		"GEOSEARCH", "k", "WITHCOORD", "WITHDIST", "WITHHASH",
		"FROMMEMBER", "a", "BYBOX", 400.0, 400.0, "KM",
	})
}

// TestGeoSearchStore pins STOREDIST and the integer reply.
func TestGeoSearchStore(t *testing.T) {
	term := &replyTerm{reply: int64(2)}
	_, err := newTypedClient(term).GeoSearchStore(context.Background()).
		To("d").Source("s").FromMember("a").ByRadius(200, Kilometers).StoredDist().Result()
	assert.Error(t, err).Nil()
	assert.Slice(t, term.argv[0]).Equal([]any{
		"GEOSEARCHSTORE", "d", "s", "FROMMEMBER", "a",
		"BYRADIUS", 200.0, "KM", "STOREDIST",
	})
}
