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

// Package refresh is the actuator's contract for dynamically refreshed items:
// the shape every starter reports its item's effective version in, the
// ready-made record-keeping core a config source controller embeds, and the
// /refresh handler that lists them all.
//
// Every item that can change under a running process — the application's
// properties, a governance root's document, a discovery cache — reports the
// same metadata: which version is in effect, since when, and whether the last
// change went through. The contract is owned by the reader (the actuator) and
// implemented by the owners: each starter registers its own Reporter bean and
// keeps its own state, nothing is recorded centrally, so the report can never
// drift from what the item is actually running. A process's /refresh is one
// glance over all of them.
//
// This package imports only the standard library. The starters that implement
// the contract import it, so it must stay a leaf.
//
// Governance roots keep their own source.Reporter contract; starter-actuator
// adapts those reports into this contract, so neither side imports the other.
package refresh

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"sync"
	"time"
)

// State is the outcome of an item's last change: for a config source, its last
// delivery; for a governance root, its last apply. The values are exclusive,
// so a report is in exactly one.
type State string

const (
	// StateReady means the item's current version is in effect.
	StateReady State = "ready"
	// StateFailed means the last change did not go through; the previous
	// version (Report.Version) is still in effect.
	StateFailed State = "failed"
)

// Refresh is the outcome of one application-wide property refresh round that a
// source's change fired.
type Refresh struct {
	// At is when the round returned.
	At time.Time `json:"at"`
	// Error is why the round failed; empty when it succeeded.
	Error string `json:"error,omitempty"`
}

// Report is one dynamically refreshed item's effective-version metadata. It
// answers "which version is in effect, since when, and how did the last change
// go".
type Report struct {
	// Item names the kind of refreshed item: "config" for a configuration
	// source, a governance root's name for its document. Reporters of one kind
	// share the name; Source tells them apart.
	Item string `json:"item"`

	// Source names where the item comes from in a form safe to show: a config
	// source's redacted source string ("apollo:host/ns?appId=..&secret=***"),
	// a governance document's origin ("etcd:/app/governance.yaml").
	Source string `json:"source"`

	// Version is the item's version in effect: the backend's native version
	// when it has one, else a content hash of what it delivered ([MapVersion]
	// for properties, a document's content version for governance). Empty
	// means the item's empty document is in effect — an absent optional
	// source, or a root no transport feeds.
	Version string `json:"version"`

	// State is the outcome of the item's last change.
	State State `json:"state"`

	// Error is the reason when State is [StateFailed].
	Error string `json:"error,omitempty"`

	// At is when this Version and State came to be. A change that delivers the
	// same version again leaves it alone, so a healthy row reads as "in effect
	// since"; every failure re-stamps it, so a failing row reads as "last
	// failed at".
	At time.Time `json:"at"`

	// LastRefresh is the most recent refresh round the item's own change fired,
	// when the item can observe one. Only the source that fired a round sees
	// how the whole round went — the other sources just see their own delivery
	// inside it — so the fact lives on the firing source's row and is never
	// rewritten by a later round another source fired. Across reports, the
	// latest LastRefresh.At is the last round and names the change that caused
	// it. Nil for an item whose change is the refresh itself (a governance
	// root: State already says how it went) or that never fired one.
	LastRefresh *Refresh `json:"last_refresh,omitempty"`
}

// Reporter is implemented by one bean per kind of refreshed item. A Reporter
// may cover several items (a config starter's sources), so it returns a slice;
// the /refresh handler concatenates them all.
type Reporter interface {
	Reports() []Report
}

// ReporterFunc adapts a reports function to [Reporter], for an item whose
// state already lives elsewhere and only needs projecting into a Report.
type ReporterFunc func() []Report

// Reports implements [Reporter].
func (f ReporterFunc) Reports() []Report { return f() }

// MapVersion derives a stable, short version from a flattened property map:
// sha256 over its key=value lines in key order, truncated to 12 hex digits —
// the same shape as a governance document's content version, so the two read
// alike in a report. Key order makes it independent of map iteration, so the
// same properties hash the same on every pod. A nil or empty map yields "",
// the empty-document version.
func MapVersion(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte{'='})
		h.Write([]byte(m[k]))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)[:6])
}

// Tracker is the record-keeping core a config source controller embeds: it
// keeps one row per source and turns the rows into [Report]s, so every config
// starter records its sources the same way and /refresh reads them the same
// way. The controller calls [Tracker.Record] from Load — the one place that
// knows what a source delivered — and [Tracker.Triggered] from its watch, with
// the result of the refresh it fired. It implements [Reporter]; the starter
// registers it as its bean.
//
// source is the display string, the starter's redacted form of the import
// source (an apollo secret=, a vault token= masked). The raw source string,
// which may carry a secret, is never handed to the Tracker.
type Tracker struct {
	item string
	// now is the clock the rows stamp with; tests replace it.
	now func() time.Time

	mu   sync.Mutex
	rows map[string]*row
}

// row is one source's recorded state. It is owned by the Tracker and only
// touched under its mutex; Reports hands out copies.
type row struct {
	version     string
	state       State
	err         string
	at          time.Time
	lastRefresh *Refresh
}

// NewTracker returns a Tracker whose reports carry item as Report.Item.
func NewTracker(item string) *Tracker {
	return &Tracker{item: item, now: time.Now, rows: map[string]*row{}}
}

// Record notes what one Load of source delivered: version is what it delivered
// ([MapVersion] of the parsed properties; empty for an absent optional source)
// and err is the Load's error (nil on success, the optional skip included). On
// failure the version already in effect stays in Report.Version — a failed
// Load did not change what the process is running — and only State, Error and
// At move.
func (t *Tracker) Record(source, version string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	r := t.rows[source]
	if r == nil {
		r = &row{}
		t.rows[source] = r
	}
	oldVersion, oldState := r.version, r.state
	if err == nil {
		r.version, r.state, r.err = version, StateReady, ""
	} else {
		r.state, r.err = StateFailed, err.Error()
	}
	// See Report.At: the same version delivered again is not a change; a new
	// version, a failure or a recovery is.
	if err != nil || version != oldVersion || oldState != StateReady {
		r.at = t.now()
	}
}

// Triggered notes the outcome of the application-wide refresh that source's
// change fired, as the controller's watch saw it return. See
// Report.LastRefresh for why the fact belongs to the firing source's row. A
// source that was never loaded has no row to carry it; the watch is installed
// from Load, so that cannot happen in a wired process and is ignored here.
func (t *Tracker) Triggered(source string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	r := t.rows[source]
	if r == nil {
		return
	}
	lr := &Refresh{At: t.now()}
	if err != nil {
		lr.Error = err.Error()
	}
	// A fresh value every time: a Report handed out earlier shares the old one
	// and keeps saying what it said.
	r.lastRefresh = lr
}

// Reports implements [Reporter]: one Report per source, sorted by Source so
// the output is stable across calls.
func (t *Tracker) Reports() []Report {
	t.mu.Lock()
	defer t.mu.Unlock()

	out := make([]Report, 0, len(t.rows))
	for source, r := range t.rows {
		out = append(out, Report{
			Item:        t.item,
			Source:      source,
			Version:     r.version,
			State:       r.state,
			Error:       r.err,
			At:          r.at,
			LastRefresh: r.lastRefresh,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Source < out[j].Source })
	return out
}
