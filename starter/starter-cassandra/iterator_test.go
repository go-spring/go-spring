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

package StarterCassandra

import (
	"context"
	"errors"
	"testing"

	"github.com/gocql/gocql"
	"go-spring.org/stdlib/testing/assert"
)

// fakePage is one scripted page: rows counts the scans it answers, pageState
// is the next-page state it reports, closeErr is what Close returns.
type fakePage struct {
	rows      int
	pos       int
	pageState []byte
	closeErr  error
	closes    int
}

func (p *fakePage) Scan(...any) bool {
	if p.pos >= p.rows {
		return false
	}
	p.pos++
	return true
}
func (p *fakePage) NumRows() int                { return p.rows }
func (p *fakePage) PageState() []byte           { return p.pageState }
func (p *fakePage) Columns() []gocql.ColumnInfo { return nil }
func (p *fakePage) Close() error                { p.closes++; return p.closeErr }

// pageFetcher scripts the page sequence and records each governed fetch.
type pageFetcher struct {
	pages  []*fakePage
	errs   []error
	states [][]byte
	ctxs   []context.Context
}

func (f *pageFetcher) fetch(ctx context.Context, pageState []byte) (PageIter, error) {
	i := len(f.ctxs)
	f.ctxs = append(f.ctxs, ctx)
	f.states = append(f.states, pageState)
	if i < len(f.errs) && f.errs[i] != nil {
		return nil, f.errs[i]
	}
	return f.pages[i], nil
}

func newIterator(ctx context.Context, f *pageFetcher) *Iterator {
	it := &Iterator{ctx: ctx, fetch: f.fetch}
	it.load()
	return it
}

// TestIteratorPagesThroughGovernedCalls pins the whole point: the first page is
// fetched once, each later page is fetched when the previous one is exhausted,
// and every fetch is a separate call carrying the caller's ctx.
func TestIteratorPagesThroughGovernedCalls(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxKey{}, "caller")
	f := &pageFetcher{pages: []*fakePage{
		{rows: 2, pageState: []byte("p2")},
		// gocql reports the last page with an EMPTY (not nil) paging state;
		// treating only nil as "no more pages" would loop back to page one.
		{rows: 2, pageState: []byte{}},
	}}
	it := newIterator(ctx, f)

	scans := 0
	for it.Scan(context.Background()) {
		scans++
	}
	assert.That(t, scans).Equal(4)
	assert.That(t, len(f.ctxs)).Equal(2) // one governed call per page
	assert.That(t, f.states[0]).Nil()
	assert.That(t, string(f.states[1])).Equal("p2")
	assert.That(t, f.ctxs[0].Value(ctxKey{})).Equal("caller")
	assert.Error(t, it.Close()).Nil()
}

// TestIteratorPageFailureSurfaces pins the error path: a failed page fetch ends
// the stream, the error reaches the caller through Close, and no page after it
// is fetched.
func TestIteratorPageFailureSurfaces(t *testing.T) {
	boom := errors.New("boom")
	f := &pageFetcher{
		pages: []*fakePage{
			{rows: 1, pageState: []byte("p2")},
			nil,
		},
		errs: []error{nil, boom},
	}
	it := newIterator(context.Background(), f)

	assert.That(t, it.Scan()).True()
	assert.That(t, it.Scan()).False()
	assert.That(t, len(f.ctxs)).Equal(2)
	assert.Error(t, it.Close()).Is(boom)
}

// TestIteratorFirstPageRejection pins the rejection shape: the first fetch
// failed, so Iter returned no iterator at all — mirrored here by load leaving
// the error set.
func TestIteratorFirstPageRejection(t *testing.T) {
	boom := errors.New("rejected")
	f := &pageFetcher{pages: []*fakePage{nil}, errs: []error{boom}}
	it := &Iterator{ctx: context.Background(), fetch: f.fetch}
	assert.That(t, it.load()).False()
	assert.Error(t, it.Close()).Is(boom)
}

// TestIteratorEmptyFirstPage pins the empty result: no rows, no next page, no
// error — Scan false and Close nil, with exactly one fetch.
func TestIteratorEmptyFirstPage(t *testing.T) {
	f := &pageFetcher{pages: []*fakePage{{rows: 0}}}
	it := newIterator(context.Background(), f)

	assert.That(t, it.Scan()).False()
	assert.That(t, len(f.ctxs)).Equal(1)
	assert.That(t, it.NumRows()).Equal(0)
	assert.Error(t, it.Close()).Nil()
}

// TestIteratorHonorsInitialPageState pins the resume case: PageState set on the
// statement is the state the FIRST page is fetched with.
func TestIteratorHonorsInitialPageState(t *testing.T) {
	f := &pageFetcher{pages: []*fakePage{{rows: 1}}}
	it := &Iterator{ctx: context.Background(), fetch: f.fetch, pageState: []byte("resume")}
	it.load()

	assert.That(t, string(f.states[0])).Equal("resume")
	assert.That(t, it.Scan()).True()
	assert.That(t, it.Scan()).False()
	assert.Error(t, it.Close()).Nil()
}

// TestIteratorCloseReleasesPages pins early exit: every page the iterator
// opened is closed exactly once, whether it was drained or abandoned.
func TestIteratorCloseReleasesPages(t *testing.T) {
	first := &fakePage{rows: 2, pageState: []byte("p2")}
	second := &fakePage{rows: 2}
	f := &pageFetcher{pages: []*fakePage{first, second}}
	it := newIterator(context.Background(), f)

	assert.That(t, it.Scan()).True() // one row of page 1
	assert.Error(t, it.Close()).Nil()
	assert.That(t, first.closes).Equal(1)
	assert.That(t, second.closes).Equal(0) // never fetched
}
