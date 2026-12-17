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

// fakeTableSession implements client.ITableSession for the adapter tests.
type fakeTableSession struct {
	insertErr    error
	execErr      error
	queryErr     error
	closeErr     error
	inserted     *client.Tablet
	execSQL      string
	querySQL     string
	queryCalls   int
	closeCalls   int
	queryTimeout *int64
}

func (s *fakeTableSession) Insert(tablet *client.Tablet) error {
	s.inserted = tablet
	return s.insertErr
}

func (s *fakeTableSession) ExecuteNonQueryStatement(sql string) error {
	s.execSQL = sql
	return s.execErr
}

func (s *fakeTableSession) ExecuteQueryStatement(sql string, timeoutMs *int64) (*client.SessionDataSet, error) {
	s.querySQL = sql
	s.queryTimeout = timeoutMs
	s.queryCalls++
	return nil, s.queryErr
}

func (s *fakeTableSession) Close() error {
	s.closeCalls++
	return s.closeErr
}

func newTestRelationalTablet() *client.Tablet {
	tablet, err := client.NewRelationalTablet("readings",
		[]*client.MeasurementSchema{
			{Measurement: "device", DataType: client.STRING},
			{Measurement: "temperature", DataType: client.DOUBLE},
		},
		[]client.ColumnCategory{client.TAG, client.FIELD}, 1)
	if err != nil {
		panic(err)
	}
	return tablet
}

func TestTableSessionInsert(t *testing.T) {
	fake := &fakeTableSession{}
	s := &tableSession{session: fake}
	tablet := newTestRelationalTablet()
	if err := s.insert(context.Background(), tablet); err != nil {
		t.Fatalf("insert returned error: %v", err)
	}
	if fake.inserted != tablet {
		t.Fatal("insert did not pass the tablet through")
	}
}

func TestTableSessionInsertRejectsNilTablet(t *testing.T) {
	fake := &fakeTableSession{}
	s := &tableSession{session: fake}
	if err := s.insert(context.Background(), nil); err == nil {
		t.Fatal("insert(nil) returned nil error")
	}
	if fake.inserted != nil {
		t.Fatal("insert reached the session for a nil tablet")
	}
}

func TestTableSessionExec(t *testing.T) {
	fake := &fakeTableSession{}
	s := &tableSession{session: fake}
	if err := s.exec(context.Background(), "CREATE TABLE readings"); err != nil {
		t.Fatalf("exec returned error: %v", err)
	}
	if fake.execSQL != "CREATE TABLE readings" {
		t.Fatalf("execSQL=%q", fake.execSQL)
	}
}

func TestTableSessionQuery(t *testing.T) {
	fake := &fakeTableSession{}
	s := &tableSession{session: fake}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := s.query(ctx, "SELECT temperature FROM readings"); err != nil {
		t.Fatalf("query returned error: %v", err)
	}
	if fake.querySQL != "SELECT temperature FROM readings" {
		t.Fatalf("querySQL=%q", fake.querySQL)
	}
	if fake.queryTimeout == nil || *fake.queryTimeout <= 0 {
		t.Fatalf("query timeout=%v, want positive", fake.queryTimeout)
	}
}

func TestTableSessionPing(t *testing.T) {
	fake := &fakeTableSession{}
	s := &tableSession{session: fake}
	if err := s.ping(context.Background()); err != nil {
		t.Fatalf("ping returned error: %v", err)
	}
	if fake.querySQL != healthQuery {
		t.Fatalf("ping query=%q, want %q", fake.querySQL, healthQuery)
	}
}

func TestTableSessionPingError(t *testing.T) {
	fake := &fakeTableSession{queryErr: errors.New("server error")}
	s := &tableSession{session: fake}
	if err := s.ping(context.Background()); err == nil {
		t.Fatal("ping returned nil error")
	}
	if fake.queryCalls != 1 {
		t.Fatalf("queryCalls=%d, want 1", fake.queryCalls)
	}
}

func TestTableSessionRelease(t *testing.T) {
	fake := &fakeTableSession{}
	s := &tableSession{session: fake}
	if err := s.release(); err != nil {
		t.Fatalf("release returned error: %v", err)
	}
	if fake.closeCalls != 1 {
		t.Fatalf("closeCalls=%d, want 1", fake.closeCalls)
	}
}

func TestTableSessionCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fake := &fakeTableSession{}
	s := &tableSession{session: fake}
	if err := s.exec(ctx, "CREATE TABLE t"); err == nil {
		t.Fatal("exec returned nil error for a canceled context")
	}
	if fake.execSQL != "" {
		t.Fatalf("exec reached the session with %q", fake.execSQL)
	}
}
