/*
 * Copyright 2026 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package StarterMongoDB

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"go-spring.org/stdlib/testing/assert"
)

// testDoc is the element type TestCursorAllReplacesCallerSlice decodes into.
type testDoc struct {
	V int `bson:"v"`
}

// newTestCursor builds a governed cursor over fixed documents, with no server
// and governance off.
func newTestCursor(t *testing.T, docs ...any) *Cursor {
	t.Helper()
	raw, err := mongo.NewCursorFromDocuments(docs, nil, nil)
	assert.Error(t, err).Nil()
	return &Cursor{raw: raw, c: &Client{chain: NewGuardCall(NewRawCall(), passExec{}, "", testProp, false)}}
}

// TestCursorAllReplacesCallerSlice pins what [Cursor.All] leaves in results:
// exactly the decoded documents, whatever the slice held before.
func TestCursorAllReplacesCallerSlice(t *testing.T) {
	docs := []any{bson.D{{Key: "v", Value: 1}}, bson.D{{Key: "v", Value: 2}}}
	tests := []struct {
		name string
		in   []testDoc
	}{
		{"nil", nil},
		{"empty", []testDoc{}},
		{"shorter", []testDoc{{9}}},
		{"same length", []testDoc{{9}, {9}}},
		{"longer", []testDoc{{9}, {9}, {9}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cur := newTestCursor(t, docs...)
			got := tt.in
			assert.Error(t, cur.All(context.Background(), &got)).Nil()
			assert.That(t, got).Equal([]testDoc{{1}, {2}})
		})
	}
}
