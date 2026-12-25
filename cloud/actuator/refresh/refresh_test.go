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

package refresh

import (
	"errors"
	"testing"
	"time"

	"go-spring.org/stdlib/testing/require"
)

// clock is a hand-set clock: every call advances by one second from start.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { c.t = c.t.Add(time.Second); return c.t }

var start = time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)

func newClock() *clock { return &clock{t: start} }

func TestRecordStampsAtOnlyOnChange(t *testing.T) {
	tr := NewTracker("config")
	cl := newClock()
	tr.now = cl.now

	// First delivery: the row comes into being.
	tr.Record("apollo:s?secret=***", "v1", nil)
	got := tr.Reports()
	require.Slice(t, got).Length(1)
	r := got[0]
	require.String(t, r.Item).Equal("config")
	require.String(t, r.Source).Equal("apollo:s?secret=***") // the display, never the key
	require.String(t, r.Version).Equal("v1")
	require.That(t, r.State).Equal(StateReady)
	require.String(t, r.Error).Equal("")
	first := r.At
	require.That(t, first).Equal(start.Add(time.Second))

	// The same version again is not a change: At stays.
	tr.Record("apollo:s?secret=***", "v1", nil)
	require.That(t, tr.Reports()[0].At).Equal(first)

	// A new version took effect.
	tr.Record("apollo:s?secret=***", "v2", nil)
	r = tr.Reports()[0]
	require.String(t, r.Version).Equal("v2")
	require.That(t, r.At).Equal(first.Add(time.Second))

	// A failure is stamped, and keeps the version that is still in effect —
	// the failed Load's (empty) version never replaces it.
	tr.Record("apollo:s?secret=***", "", errors.New("dial failed"))
	r = tr.Reports()[0]
	require.That(t, r.State).Equal(StateFailed)
	require.String(t, r.Error).Equal("dial failed")
	require.String(t, r.Version).Equal("v2")
	require.That(t, r.At).Equal(first.Add(2 * time.Second))

	// Every failure re-stamps.
	tr.Record("apollo:s?secret=***", "", errors.New("dial failed"))
	require.That(t, tr.Reports()[0].At).Equal(first.Add(3 * time.Second))

	// A recovery is stamped even though the version did not change.
	tr.Record("apollo:s?secret=***", "v2", nil)
	r = tr.Reports()[0]
	require.That(t, r.State).Equal(StateReady)
	require.That(t, r.At).Equal(first.Add(4 * time.Second))
}

func TestRecordAbsentOptionalIsAnEmptyDocument(t *testing.T) {
	tr := NewTracker("config")
	cl := newClock()
	tr.now = cl.now

	// An absent optional source is a successful delivery of nothing.
	tr.Record("file:/etc/app/optional.yaml", "", nil)
	r := tr.Reports()[0]
	require.That(t, r.State).Equal(StateReady)
	require.String(t, r.Version).Equal("")
	at := r.At

	tr.Record("file:/etc/app/optional.yaml", "", nil)
	require.That(t, tr.Reports()[0].At).Equal(at)
}

func TestTriggeredBelongsToTheFiringSource(t *testing.T) {
	tr := NewTracker("config")
	cl := newClock()
	tr.now = cl.now
	tr.Record("a", "va", nil)
	tr.Record("b", "vb", nil)

	tr.Triggered("a", errors.New("bind failed"))

	var a, b Report
	for _, r := range tr.Reports() {
		switch r.Source {
		case "a":
			a = r
		case "b":
			b = r
		}
	}
	require.That(t, a.LastRefresh).NotNil()
	require.That(t, a.LastRefresh.At).Equal(start.Add(3 * time.Second))
	require.String(t, a.LastRefresh.Error).Equal("bind failed")
	require.That(t, b.LastRefresh).Nil()

	// A later round fired by b leaves a's fact alone.
	tr.Triggered("b", nil)
	for _, r := range tr.Reports() {
		if r.Source == "b" {
			require.That(t, r.LastRefresh).NotNil()
			require.String(t, r.LastRefresh.Error).Equal("")
		}
		if r.Source == "a" {
			require.String(t, r.LastRefresh.Error).Equal("bind failed")
		}
	}

	// A source that was never loaded has no row to carry a round.
	tr.Triggered("never", nil)
	require.Slice(t, tr.Reports()).Length(2)
}

func TestReportsAreCopiesSortedBySource(t *testing.T) {
	tr := NewTracker("config")
	tr.Record("c", "1", nil)
	tr.Record("a", "2", nil)
	tr.Record("b", "3", nil)

	got := tr.Reports()
	require.Slice(t, []string{got[0].Source, got[1].Source, got[2].Source}).Equal([]string{"a", "b", "c"})

	// A report handed out earlier is not rewritten by a later round.
	tr.Triggered("a", nil)
	require.That(t, got[0].LastRefresh).Nil()
	require.That(t, tr.Reports()[0].LastRefresh).NotNil()
}

func TestTrackerIsReporter(t *testing.T) {
	var r Reporter = NewTracker("config")
	require.Slice(t, r.Reports()).Empty()
}

func TestReporterFunc(t *testing.T) {
	f := ReporterFunc(func() []Report { return []Report{{Item: "x"}} })
	require.Slice(t, f.Reports()).Length(1)
}

func TestMapVersion(t *testing.T) {
	require.String(t, MapVersion(nil)).Equal("")
	require.String(t, MapVersion(map[string]string{})).Equal("")

	a := map[string]string{}
	for _, k := range []string{"z", "m", "a"} {
		a[k] = k + "!"
	}
	b := map[string]string{}
	for _, k := range []string{"a", "z", "m"} {
		b[k] = k + "!"
	}
	va, vb := MapVersion(a), MapVersion(b)
	require.String(t, va).NotEqual("")
	require.String(t, va).Equal(vb) // independent of map iteration order
	require.String(t, va).IsHex()
	require.String(t, va).Length(12)

	a["a"] = "changed"
	require.String(t, MapVersion(a)).NotEqual(va)

	// Separator boundaries: {"a":"b\nc"} and {"a":"b","c":""} are different maps.
	require.String(t, MapVersion(map[string]string{"a": "b\nc"})).
		NotEqual(MapVersion(map[string]string{"a": "b", "c": ""}))
}
