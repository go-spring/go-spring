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

package StarterIoTDB

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
)

// testProp is the propagator the tests hand to the operation builder.
var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// passExec is the seam fake for a governance-off executor. Production always
// hands the guarded layer a real executor, so a test that wants no governance
// gives it one that changes nothing.
type passExec struct{}

func (passExec) Execute(ctx context.Context, _ chain.Operation, _ *chain.Recorder, fn chain.RoundFunc) error {
	return fn(ctx, new(chain.Round))
}

func (passExec) Close() error { return nil }

// fakeSession is the model-neutral session the Client tests drive.
type fakeSession struct {
	insertErr error
	execErr   error
	queryErr  error
	pingErr   error
	inserted  *client.Tablet
	execSQL   string
	querySQL  string
	pinged    bool
	releases  int
	dataSet   dataSet
	// pingBlock, when set, holds ping until closed (to model a driver call that
	// ignores its context); pingReturned / releaseDone let a test wait for the
	// background probe to drain without racing on the counters.
	pingBlock    chan struct{}
	pingReturned chan struct{}
	releaseDone  chan struct{}
}

func (s *fakeSession) insert(tablet *client.Tablet) error {
	s.inserted = tablet
	return s.insertErr
}

func (s *fakeSession) exec(sql string) error {
	s.execSQL = sql
	return s.execErr
}

func (s *fakeSession) query(_ context.Context, sql string) (dataSet, error) {
	s.querySQL = sql
	if s.dataSet != nil {
		return s.dataSet, nil
	}
	return nil, s.queryErr
}

func (s *fakeSession) ping(_ context.Context) error {
	s.pinged = true
	if s.pingBlock != nil {
		<-s.pingBlock
	}
	if s.pingReturned != nil {
		close(s.pingReturned)
	}
	return s.pingErr
}

func (s *fakeSession) release() error {
	s.releases++
	if s.releaseDone != nil {
		close(s.releaseDone)
	}
	return nil
}

// fakePool lends one scripted session.
type fakePool struct {
	session    session
	acquireErr error
	acquires   int
	closes     int
}

func (p *fakePool) acquire() (session, error) {
	p.acquires++
	if p.acquireErr != nil {
		return nil, p.acquireErr
	}
	if p.session == nil {
		return nil, errors.New("no session")
	}
	return p.session, nil
}

func (p *fakePool) close() {
	p.closes++
}

// newTestClient builds a Client over pool with no executor (the chain runs
// inline) and a test propagator.
func newTestClient(pool sessionPool) *Client {
	return &Client{
		pool:        pool,
		chain:       NewGuardCall(NewRawCall(), passExec{}, "iotdb:test"),
		prop:        testProp,
		pingTimeout: time.Second,
	}
}

func newTestTablet() *client.Tablet {
	tablet, err := client.NewTablet("root.test.d1",
		[]*client.MeasurementSchema{{Measurement: "value", DataType: client.DOUBLE}}, 1)
	if err != nil {
		panic(err)
	}
	return tablet
}

func TestClientInsert(t *testing.T) {
	sess := &fakeSession{}
	pool := &fakePool{session: sess}
	c := newTestClient(pool)
	tablet := newTestTablet()

	if err := c.Insert(context.Background(), tablet); err != nil {
		t.Fatalf("Insert returned error: %v", err)
	}
	if sess.inserted != tablet {
		t.Fatalf("Insert did not pass the tablet through")
	}
	if sess.releases != 1 || pool.acquires != 1 {
		t.Fatalf("releases=%d acquires=%d, want 1 and 1", sess.releases, pool.acquires)
	}
}

func TestClientInsertNilTablet(t *testing.T) {
	pool := &fakePool{session: &fakeSession{}}
	c := newTestClient(pool)
	if err := c.Insert(context.Background(), nil); err == nil {
		t.Fatal("Insert(nil) returned nil error")
	}
	if pool.acquires != 0 {
		t.Fatalf("acquires=%d, want 0", pool.acquires)
	}
}

func TestClientInsertReleasesOnError(t *testing.T) {
	sess := &fakeSession{insertErr: errors.New("insert failed")}
	c := newTestClient(&fakePool{session: sess})
	if err := c.Insert(context.Background(), newTestTablet()); err == nil {
		t.Fatal("Insert returned nil error")
	}
	if sess.releases != 1 {
		t.Fatalf("releases=%d, want 1", sess.releases)
	}
}

func TestClientExec(t *testing.T) {
	sess := &fakeSession{}
	pool := &fakePool{session: sess}
	c := newTestClient(pool)

	const sql = "CREATE DATABASE iotdb_test"
	if err := c.Exec(context.Background(), sql); err != nil {
		t.Fatalf("Exec returned error: %v", err)
	}
	if sess.execSQL != sql {
		t.Fatalf("execSQL=%q, want %q", sess.execSQL, sql)
	}
	if sess.releases != 1 || pool.acquires != 1 {
		t.Fatalf("releases=%d acquires=%d, want 1 and 1", sess.releases, pool.acquires)
	}
}

func TestClientExecRejectsUse(t *testing.T) {
	for _, sql := range []string{
		"USE db",
		" use db ",
		";\nUSE  db",
		"/* comment */ USE db",
		"-- comment\nUSE db",
		"SELECT 1; /* comment */ USE db",
	} {
		pool := &fakePool{session: &fakeSession{}}
		c := newTestClient(pool)
		if err := c.Exec(context.Background(), sql); err == nil {
			t.Fatalf("Exec(%q) returned nil error", sql)
		}
		if pool.acquires != 0 {
			t.Fatalf("Exec(%q) acquired %d sessions, want 0", sql, pool.acquires)
		}
	}
}

func TestClientQueryRejectsUse(t *testing.T) {
	for _, sql := range []string{
		"USE db",
		"/* comment */ USE db",
		"-- comment\nUSE db",
	} {
		pool := &fakePool{session: &fakeSession{}}
		c := newTestClient(pool)
		if err := c.Query(context.Background(), sql, func(*Rows) error {
			t.Fatal("query callback ran for a rejected USE")
			return nil
		}); err == nil {
			t.Fatalf("Query(%q) returned nil error", sql)
		}
		if pool.acquires != 0 {
			t.Fatalf("Query(%q) acquired %d sessions, want 0", sql, pool.acquires)
		}
	}
}

func TestClientExecAllowsSelect(t *testing.T) {
	sess := &fakeSession{}
	c := newTestClient(&fakePool{session: sess})
	if err := c.Exec(context.Background(), "SELECT * FROM t"); err != nil {
		t.Fatalf("Exec returned error: %v", err)
	}
	if sess.execSQL != "SELECT * FROM t" {
		t.Fatalf("execSQL=%q", sess.execSQL)
	}
}

func TestClientExecContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pool := &fakePool{session: &fakeSession{}}
	c := newTestClient(pool)
	if err := c.Exec(ctx, "CREATE DATABASE x"); err == nil {
		t.Fatal("Exec returned nil error for a canceled context")
	}
	if pool.acquires != 0 {
		t.Fatalf("acquires=%d, want 0", pool.acquires)
	}
}

func TestClientQueryReleasesOnError(t *testing.T) {
	sess := &fakeSession{queryErr: errors.New("query failed")}
	c := newTestClient(&fakePool{session: sess})
	called := false
	if err := c.Query(context.Background(), "SELECT 1", func(*Rows) error {
		called = true
		return nil
	}); err == nil {
		t.Fatal("Query returned nil error")
	}
	if called {
		t.Fatal("callback ran for a failed query")
	}
	if sess.releases != 1 {
		t.Fatalf("releases=%d, want 1", sess.releases)
	}
}

func TestClientQueryNilResult(t *testing.T) {
	sess := &fakeSession{}
	c := newTestClient(&fakePool{session: sess})
	if err := c.Query(context.Background(), "SELECT 1", func(*Rows) error {
		t.Fatal("callback ran for a nil result set")
		return nil
	}); err == nil {
		t.Fatal("Query returned nil error for a nil result set")
	}
	if sess.releases != 1 {
		t.Fatalf("releases=%d, want 1", sess.releases)
	}
}

func TestClientQueryNilCallback(t *testing.T) {
	pool := &fakePool{session: &fakeSession{}}
	c := newTestClient(pool)
	if err := c.Query(context.Background(), "SELECT 1", nil); err == nil {
		t.Fatal("Query with a nil callback returned nil error")
	}
	if pool.acquires != 0 {
		t.Fatalf("acquires=%d, want 0", pool.acquires)
	}
}

func TestClientAcquireError(t *testing.T) {
	acquireErr := errors.New("pool exhausted")
	pool := &fakePool{acquireErr: acquireErr}
	c := newTestClient(pool)
	err := c.Insert(context.Background(), newTestTablet())
	if !errors.Is(err, acquireErr) {
		t.Fatalf("error=%v, want %v", err, acquireErr)
	}
}

func TestHealthCheck(t *testing.T) {
	for _, tc := range []struct {
		name      string
		pingErr   error
		wantError bool
	}{
		{name: "ok"},
		{name: "error", pingErr: errors.New("ping failed"), wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sess := &fakeSession{pingErr: tc.pingErr}
			c := newTestClient(&fakePool{session: sess})
			err := HealthCheck(context.Background(), c)
			if (err != nil) != tc.wantError {
				t.Fatalf("error=%v, wantError=%v", err, tc.wantError)
			}
			if !sess.pinged {
				t.Fatal("HealthCheck did not ping")
			}
			if sess.releases != 1 {
				t.Fatalf("releases=%d, want 1", sess.releases)
			}
		})
	}
}

func TestHealthCheckContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sess := &fakeSession{}
	pool := &fakePool{session: sess}
	c := newTestClient(pool)
	if err := HealthCheck(ctx, c); err == nil {
		t.Fatal("HealthCheck returned nil error for a canceled context")
	}
	if pool.acquires != 0 {
		t.Fatalf("acquires=%d, want 0", pool.acquires)
	}
}

// TestHealthCheckBoundsPingByTimeout proves the starter's own probe returns at
// ping-timeout even when the driver's ping ignores its context, and that the
// borrowed session is released once the underlying call returns.
func TestHealthCheckBoundsPingByTimeout(t *testing.T) {
	release := make(chan struct{})
	returned := make(chan struct{})
	released := make(chan struct{})
	sess := &fakeSession{pingBlock: release, pingReturned: returned, releaseDone: released}
	c := newTestClient(&fakePool{session: sess})
	c.pingTimeout = 50 * time.Millisecond

	start := time.Now()
	err := HealthCheck(context.Background(), c)
	if err == nil || !strings.Contains(err.Error(), "timed out after 50ms") {
		t.Fatalf("error=%v, want ping timeout", err)
	}
	if time.Since(start) >= time.Second {
		t.Fatalf("HealthCheck did not return at ping-timeout")
	}
	close(release)
	<-returned
	<-released
}

func TestDestroy(t *testing.T) {
	pool := &fakePool{session: &fakeSession{}}
	c := newTestClient(pool)
	if err := c.Close(); err != nil {
		t.Fatalf("Close returned error: %v", err)
	}
	if pool.closes != 1 {
		t.Fatalf("closes=%d, want 1", pool.closes)
	}
}

// recordingCall records how many times it was entered and delegates to the
// chain it wraps.
type recordingCall struct {
	InnerCall
	runs int
}

func (r *recordingCall) Run(ctx context.Context, op chain.Operation, fn func(context.Context) error) error {
	r.runs++
	return r.InnerCall.Run(ctx, op, fn)
}

func TestSetCallWrapper(t *testing.T) {
	pool := &fakePool{session: &fakeSession{}}
	c := newTestClient(pool)
	layer := &recordingCall{InnerCall: c.chain}
	c.SetCallWrapper(func(head InnerCall) InnerCall {
		layer.InnerCall = head
		return layer
	})
	if err := c.Exec(context.Background(), "CREATE DATABASE x"); err != nil {
		t.Fatalf("Exec returned error: %v", err)
	}
	if layer.runs != 1 {
		t.Fatalf("layer runs=%d, want 1", layer.runs)
	}
}
