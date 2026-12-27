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

// Geospatial commands over the family client: the typed, chainable surface
// ported from the lvan100/redis design. The deprecated GEORADIUS /
// GEORADIUSBYMEMBER family is deliberately absent: GEOSEARCH/GEOSEARCHSTORE
// cover it, and are what new code should use.

package redis

import "context"

// GeoUnit is the distance unit a geospatial command works in.
type GeoUnit string

const (
	Meters     GeoUnit = "M"
	Kilometers GeoUnit = "KM"
	Miles      GeoUnit = "MI"
	Feet       GeoUnit = "FT"
)

// GeoMember is one GEOADD triple: a position and the member stored at it.
type GeoMember struct {
	Lon    float64
	Lat    float64
	Member any
}

// CmdGeoAdd is the chainable form of GEOADD: the chain emits the command's
// words in wire order — flags first, then one Add per triple.
type CmdGeoAdd struct{ *Cmd[int64] }

func (c CmdGeoAdd) Nx() CmdGeoAdd { c.opt("NX"); return c }
func (c CmdGeoAdd) Xx() CmdGeoAdd { c.opt("XX"); return c }
func (c CmdGeoAdd) Ch() CmdGeoAdd { c.opt("CH"); return c }

// Add appends one longitude/latitude/member triple, the command's required
// payload.
func (c CmdGeoAdd) Add(m GeoMember) CmdGeoAdd {
	c.opt(m.Lon, m.Lat, m.Member)
	return c
}

// CmdGeoDist is the chainable form of GEODIST: the unit node is optional and
// defaults to meters.
type CmdGeoDist struct{ *Cmd[float64] }

func (c CmdGeoDist) M() CmdGeoDist  { c.opt("M"); return c }
func (c CmdGeoDist) Km() CmdGeoDist { c.opt("KM"); return c }
func (c CmdGeoDist) Mi() CmdGeoDist { c.opt("MI"); return c }
func (c CmdGeoDist) Ft() CmdGeoDist { c.opt("FT"); return c }

// CmdGeoSearch is the chainable form of GEOSEARCH: the FROM and BY nodes are
// mandatory (the server rejects the command without them), then ASC/DESC and
// COUNT refine it.
type CmdGeoSearch struct{ *Cmd[[]string] }

func (c CmdGeoSearch) FromMember(member string) CmdGeoSearch {
	c.opt("FROMMEMBER", member)
	return c
}

func (c CmdGeoSearch) FromLonLat(lon, lat float64) CmdGeoSearch {
	c.opt("FROMLONLAT", lon, lat)
	return c
}

func (c CmdGeoSearch) ByRadius(radius float64, unit GeoUnit) CmdGeoSearch {
	c.opt("BYRADIUS", radius, string(unit))
	return c
}

func (c CmdGeoSearch) ByBox(width, height float64, unit GeoUnit) CmdGeoSearch {
	c.opt("BYBOX", width, height, string(unit))
	return c
}

func (c CmdGeoSearch) Asc() CmdGeoSearch  { c.opt("ASC"); return c }
func (c CmdGeoSearch) Desc() CmdGeoSearch { c.opt("DESC"); return c }

func (c CmdGeoSearch) Count(n int64) CmdGeoSearch {
	c.opt("COUNT", n)
	return c
}

func (c CmdGeoSearch) CountAny(n int64) CmdGeoSearch {
	c.opt("COUNT", n, "ANY")
	return c
}

// CmdGeoSearchDetail is the chainable form of GEOSEARCH with distance, hash
// and coordinates requested for every member.
type CmdGeoSearchDetail struct{ *Cmd[[]GeoLocation] }

func (c CmdGeoSearchDetail) FromMember(member string) CmdGeoSearchDetail {
	c.opt("FROMMEMBER", member)
	return c
}

func (c CmdGeoSearchDetail) FromLonLat(lon, lat float64) CmdGeoSearchDetail {
	c.opt("FROMLONLAT", lon, lat)
	return c
}

func (c CmdGeoSearchDetail) ByRadius(radius float64, unit GeoUnit) CmdGeoSearchDetail {
	c.opt("BYRADIUS", radius, string(unit))
	return c
}

func (c CmdGeoSearchDetail) ByBox(width, height float64, unit GeoUnit) CmdGeoSearchDetail {
	c.opt("BYBOX", width, height, string(unit))
	return c
}

func (c CmdGeoSearchDetail) Asc() CmdGeoSearchDetail  { c.opt("ASC"); return c }
func (c CmdGeoSearchDetail) Desc() CmdGeoSearchDetail { c.opt("DESC"); return c }

func (c CmdGeoSearchDetail) Count(n int64) CmdGeoSearchDetail {
	c.opt("COUNT", n)
	return c
}

func (c CmdGeoSearchDetail) CountAny(n int64) CmdGeoSearchDetail {
	c.opt("COUNT", n, "ANY")
	return c
}

// CmdGeoSearchStore is the chainable form of GEOSEARCHSTORE. To names the
// destination key, Source the key searched; StoredDist stores the distance as
// the destination's score instead of the geohash.
type CmdGeoSearchStore struct{ *Cmd[int64] }

func (c CmdGeoSearchStore) To(destination string) CmdGeoSearchStore {
	c.WithWriteKeyPos(len(c.Args()))
	c.opt(destination)
	return c
}

func (c CmdGeoSearchStore) Source(source string) CmdGeoSearchStore {
	c.WithKeyPos(len(c.Args()))
	c.opt(source)
	return c
}

func (c CmdGeoSearchStore) FromMember(member string) CmdGeoSearchStore {
	c.opt("FROMMEMBER", member)
	return c
}

func (c CmdGeoSearchStore) FromLonLat(lon, lat float64) CmdGeoSearchStore {
	c.opt("FROMLONLAT", lon, lat)
	return c
}

func (c CmdGeoSearchStore) ByRadius(radius float64, unit GeoUnit) CmdGeoSearchStore {
	c.opt("BYRADIUS", radius, string(unit))
	return c
}

func (c CmdGeoSearchStore) ByBox(width, height float64, unit GeoUnit) CmdGeoSearchStore {
	c.opt("BYBOX", width, height, string(unit))
	return c
}

func (c CmdGeoSearchStore) Asc() CmdGeoSearchStore  { c.opt("ASC"); return c }
func (c CmdGeoSearchStore) Desc() CmdGeoSearchStore { c.opt("DESC"); return c }

func (c CmdGeoSearchStore) Count(n int64) CmdGeoSearchStore {
	c.opt("COUNT", n)
	return c
}

func (c CmdGeoSearchStore) CountAny(n int64) CmdGeoSearchStore {
	c.opt("COUNT", n, "ANY")
	return c
}

func (c CmdGeoSearchStore) StoredDist() CmdGeoSearchStore { c.opt("STOREDIST"); return c }

// GeoAdd starts a GEOADD: chain the optional flags, then one Add per triple.
func (x Commands) GeoAdd(ctx context.Context, key string) *CmdGeoAdd {
	c := x.newCmd("GEOADD", key)
	c.keyPos = keyPosFirst
	c.writeKeyPos = keyPosFirst
	return &CmdGeoAdd{Cmd: NewCmd[int64](ctx, c)}
}

func (x Commands) GeoDist(ctx context.Context, key, member1, member2 string) *CmdGeoDist {
	c := x.newCmd("GEODIST", key, member1, member2)
	c.keyPos = keyPosFirst
	return &CmdGeoDist{Cmd: NewCmd[float64](ctx, c)}
}

// GeoHash answers the Geohash string of each member.
func (x Commands) GeoHash(ctx context.Context, key string, members ...string) *Cmd[[]string] {
	args := []any{key}
	for _, member := range members {
		args = append(args, member)
	}
	c := x.newCmd("GEOHASH", args...)
	c.keyPos = keyPosFirst
	return NewCmd[[]string](ctx, c)
}

// GeoPos answers each member's position (nil for a missing member), so the
// reply type is []*GeoPos.
func (x Commands) GeoPos(ctx context.Context, key string, members ...string) *Cmd[[]*GeoPos] {
	args := []any{key}
	for _, member := range members {
		args = append(args, member)
	}
	c := x.newCmd("GEOPOS", args...)
	c.keyPos = keyPosFirst
	return NewCmd[[]*GeoPos](ctx, c)
}

// GeoSearch answers the members inside the region.
func (x Commands) GeoSearch(ctx context.Context, key string) *CmdGeoSearch {
	c := x.newCmd("GEOSEARCH", key)
	c.keyPos = keyPosFirst
	return &CmdGeoSearch{Cmd: NewCmd[[]string](ctx, c)}
}

// GeoSearchDetail answers members with their distance, hash and position.
func (x Commands) GeoSearchDetail(ctx context.Context, key string) *CmdGeoSearchDetail {
	c := x.newCmd("GEOSEARCH", key, "WITHCOORD", "WITHDIST", "WITHHASH")
	c.keyPos = keyPosFirst
	return &CmdGeoSearchDetail{Cmd: NewCmd[[]GeoLocation](ctx, c)}
}

// GeoSearchStore writes the members inside the region into destination: chain
// To and Source, then the region and refinements.
func (x Commands) GeoSearchStore(ctx context.Context) *CmdGeoSearchStore {
	c := x.newCmd("GEOSEARCHSTORE")
	return &CmdGeoSearchStore{Cmd: NewCmd[int64](ctx, c)}
}
