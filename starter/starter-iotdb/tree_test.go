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
	"testing"
	"time"

	"github.com/apache/iotdb-client-go/v2/client"
)

// fakeTreeOps implements treeSessionOps for the adapter tests.
type fakeTreeOps struct {
	insertErr    error
	execErr      error
	queryErr     error
	pingErr      error
	inserted     *client.Tablet
	sorted       bool
	execSQL      string
	querySQL     string
	queryCalls   int
	pinged       bool
	queryTimeout *int64
}

func (f *fakeTreeOps) InsertTablet(tablet *client.Tablet, sorted bool) error {
	f.inserted = tablet
	f.sorted = sorted
	return f.insertErr
}

func (f *fakeTreeOps) ExecuteNonQueryStatement(sql string) error {
	f.execSQL = sql
	return f.execErr
}

func (f *fakeTreeOps) ExecuteQueryStatement(sql string, timeoutMs *int64) (*client.SessionDataSet, error) {
	f.querySQL = sql
	f.queryTimeout = timeoutMs
	f.queryCalls++
	return nil, f.queryErr
}

func (f *fakeTreeOps) Ping(_ context.Context) error {
	f.pinged = true
	return f.pingErr
}

func newTestTreeTablet() *client.Tablet {
	tablet, err := client.NewTablet("root.test.d1",
		[]*client.MeasurementSchema{{Measurement: "temperature", DataType: client.DOUBLE}}, 1)
	if err != nil {
		panic(err)
	}
	return tablet
}

func newTestTreeSession(ops treeSessionOps) (*treeSession, *int) {
	releases := new(int)
	return &treeSession{
		ops: ops,
		releaseFn: func() error {
			(*releases)++
			return nil
		},
	}, releases
}

func TestTreeSessionInsert(t *testing.T) {
	ops := &fakeTreeOps{}
	s, _ := newTestTreeSession(ops)
	tablet := newTestTreeTablet()
	if err := s.insert(context.Background(), tablet); err != nil {
		t.Fatalf("insert returned error: %v", err)
	}
	if ops.inserted != tablet {
		t.Fatal("insert did not pass the tablet through")
	}
	if ops.sorted {
		t.Fatal("insert asked the session to treat the tablet as sorted")
	}
}

func TestTreeSessionInsertRejectsNilTablet(t *testing.T) {
	ops := &fakeTreeOps{}
	s, _ := newTestTreeSession(ops)
	if err := s.insert(context.Background(), nil); err == nil {
		t.Fatal("insert(nil) returned nil error")
	}
	if ops.inserted != nil {
		t.Fatal("insert reached the session for a nil tablet")
	}
}

func TestTreeSessionExec(t *testing.T) {
	ops := &fakeTreeOps{}
	s, _ := newTestTreeSession(ops)
	if err := s.exec(context.Background(), "CREATE TIMESERIES root.test.d1.temperature"); err != nil {
		t.Fatalf("exec returned error: %v", err)
	}
	if ops.execSQL != "CREATE TIMESERIES root.test.d1.temperature" {
		t.Fatalf("execSQL=%q", ops.execSQL)
	}
}

func TestTreeSessionQuery(t *testing.T) {
	ops := &fakeTreeOps{}
	s, _ := newTestTreeSession(ops)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := s.query(ctx, "SELECT temperature FROM root.test.d1"); err != nil {
		t.Fatalf("query returned error: %v", err)
	}
	if ops.querySQL != "SELECT temperature FROM root.test.d1" {
		t.Fatalf("querySQL=%q", ops.querySQL)
	}
	if ops.queryTimeout == nil || *ops.queryTimeout <= 0 {
		t.Fatalf("query timeout=%v, want positive", ops.queryTimeout)
	}
}

func TestTreeSessionPing(t *testing.T) {
	for _, tc := range []struct {
		name      string
		pingErr   error
		wantError bool
	}{
		{name: "ok"},
		{name: "error", pingErr: errors.New("ping failed"), wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops := &fakeTreeOps{pingErr: tc.pingErr}
			s, _ := newTestTreeSession(ops)
			err := s.ping(context.Background())
			if (err != nil) != tc.wantError {
				t.Fatalf("error=%v, wantError=%v", err, tc.wantError)
			}
			if !ops.pinged {
				t.Fatal("ping did not reach the session")
			}
		})
	}
}

func TestTreeSessionRelease(t *testing.T) {
	s, releases := newTestTreeSession(&fakeTreeOps{})
	if err := s.release(); err != nil {
		t.Fatalf("release returned error: %v", err)
	}
	if *releases != 1 {
		t.Fatalf("releases=%d, want 1", *releases)
	}
}
