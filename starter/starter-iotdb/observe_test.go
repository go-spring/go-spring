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
	"github.com/apache/thrift/lib/go/thrift"
)

func TestOperationIdentity(t *testing.T) {
	op := operation(context.Background(), testProp, "query", "SELECT 1")
	if op.Request.System != iotdbSystem {
		t.Fatalf("system=%q, want %q", op.Request.System, iotdbSystem)
	}
	if op.Request.Action != "query" {
		t.Fatalf("action=%q", op.Request.Action)
	}
	if op.Observe.Metric.Name != "db.client" {
		t.Fatalf("metric name=%q", op.Observe.Metric.Name)
	}
	if op.Observe.Log.Tag != accessTag {
		t.Fatal("access tag is not the starter's tag")
	}
	metricAttrs := map[string]string{}
	for _, kv := range op.Observe.Metric.Attrs {
		metricAttrs[string(kv.Key)] = kv.Value.AsString()
	}
	if metricAttrs["db.system"] != iotdbSystem || metricAttrs["db.operation"] != "query" {
		t.Fatalf("metric attrs=%v", metricAttrs)
	}
	if _, ok := metricAttrs["db.statement"]; ok {
		t.Fatal("db.statement must not be a metric label")
	}
	spanAttrs := map[string]string{}
	for _, kv := range op.Observe.Span.Attrs {
		spanAttrs[string(kv.Key)] = kv.Value.AsString()
	}
	if spanAttrs["db.statement"] != "SELECT 1" {
		t.Fatalf("span attrs=%v", spanAttrs)
	}
}

func TestIsRetryableError(t *testing.T) {
	if isRetryableError(nil) {
		t.Fatal("nil error classified as retryable")
	}
	if isRetryableError(&client.ExecutionError{Code: 1, Message: "bad query"}) {
		t.Fatal("server verdict classified as retryable")
	}
	if isRetryableError(errors.New("local error")) {
		t.Fatal("plain local error classified as retryable")
	}
	if !isRetryableError(thrift.NewTTransportException(thrift.END_OF_FILE, "EOF")) {
		t.Fatal("thrift transport exception not classified as retryable")
	}
}

func TestIsServerError(t *testing.T) {
	if isServerError(nil) {
		t.Fatal("nil error classified as a server error")
	}
	if isServerError(errors.New("transport failed")) {
		t.Fatal("generic error classified as a server error")
	}
	if !isServerError(&client.ExecutionError{Code: 1, Message: "bad query"}) {
		t.Fatal("ExecutionError not classified as a server error")
	}
	if !isServerError(&client.BatchError{Message: "batch failed"}) {
		t.Fatal("BatchError not classified as a server error")
	}
}
