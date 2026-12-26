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

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
)

// fakeDataSet is a scripted result set: rows counts down and lets tests stop
// with an error.
type fakeDataSet struct {
	rows    int
	nextErr error
	closes  int
}

func (d *fakeDataSet) Next() (bool, error) {
	if d.nextErr != nil {
		return false, d.nextErr
	}
	if d.rows <= 0 {
		return false, nil
	}
	d.rows--
	return true, nil
}

func (d *fakeDataSet) Close() error {
	d.closes++
	return nil
}

func (d *fakeDataSet) raw() *client.SessionDataSet { return nil }

// captureCall records the operations it sees and delegates to the chain it
// wraps.
type captureCall struct {
	InnerCall
	ops []chain.Operation
}

func (c *captureCall) Run(ctx context.Context, op chain.Operation, fn func(context.Context) error) error {
	c.ops = append(c.ops, op)
	return c.InnerCall.Run(ctx, op, fn)
}

func TestRowsNextIsGoverned(t *testing.T) {
	ds := &fakeDataSet{rows: 2}
	pool := &fakePool{session: &fakeSession{dataSet: ds}}
	c := newTestClient(pool)
	layer := &captureCall{InnerCall: c.chain}
	c.SetCallWrapper(func(head InnerCall) InnerCall {
		layer.InnerCall = head
		return layer
	})

	var got int
	if err := c.Query(context.Background(), "SELECT temperature FROM readings", func(rows *Rows) error {
		for {
			ok, err := rows.Next(context.Background())
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			got++
		}
	}); err != nil {
		t.Fatalf("Query returned error: %v", err)
	}
	if got != 2 {
		t.Fatalf("rows=%d, want 2", got)
	}
	if ds.closes != 1 {
		t.Fatalf("result set closes=%d, want 1", ds.closes)
	}
	var fetchOps int
	for _, op := range layer.ops {
		if op.Request.Action == "fetch" {
			fetchOps++
		}
	}
	if fetchOps != 3 {
		t.Fatalf("fetch operations=%d, want 3 (each Next is governed)", fetchOps)
	}
}

func TestRowsNextError(t *testing.T) {
	nextErr := errors.New("fetch failed")
	ds := &fakeDataSet{nextErr: nextErr}
	pool := &fakePool{session: &fakeSession{dataSet: ds}}
	c := newTestClient(pool)
	if err := c.Query(context.Background(), "SELECT 1", func(rows *Rows) error {
		if _, err := rows.Next(context.Background()); !errors.Is(err, nextErr) {
			t.Fatalf("Next error=%v, want %v", err, nextErr)
		}
		return nil
	}); err != nil {
		t.Fatalf("Query returned error: %v", err)
	}
}

func TestRowsNilAndClose(t *testing.T) {
	var nilRows *Rows
	if _, err := nilRows.Next(context.Background()); err == nil {
		t.Fatal("nil Rows.Next returned nil error")
	}
	if err := nilRows.Close(); err == nil {
		t.Fatal("nil Rows.Close returned nil error")
	}

	ds := &fakeDataSet{}
	rows := &Rows{dataSet: ds}
	if err := rows.Close(); err != nil {
		t.Fatalf("Close returned error: %v", err)
	}
	if ds.closes != 1 {
		t.Fatalf("closes=%d, want 1", ds.closes)
	}
}
