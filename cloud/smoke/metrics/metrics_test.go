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

package metrics

import (
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

const body = `# HELP http_server_request_duration_seconds_count requests
# TYPE http_server_request_duration_seconds_count counter
http_server_request_duration_seconds_count{code="200",http_route="/hello",method="GET"} 4
http_server_request_duration_seconds_count{code="500",http_route="/hello",method="GET"} 1
http_server_request_duration_seconds_count{code="200",http_route="/other",method="GET"} 7
http_server_request_duration_seconds_bucket{http_route="/hello",le="0.1"} 4
go_goroutines 12
kitex_server_throughput{status="succeed"} 3
kitex_server_throughput{status="succeed"} 2.5
bad_value{a="b"} nan
`

func TestSum(t *testing.T) {
	assert.That(t, Sum(body, "http_server_request_duration_seconds_count", map[string]string{"http_route": "/hello"})).Equal(5.0)
	assert.That(t, Sum(body, "http_server_request_duration_seconds_count", map[string]string{"http_route": "/hello", "code": "200"})).Equal(4.0)
	assert.That(t, Sum(body, "kitex_server_throughput", map[string]string{"status": "succeed"})).Equal(5.5)
	assert.That(t, Sum(body, "go_goroutines", nil)).Equal(12.0)
	// A longer name that merely starts with the metric is a different series.
	assert.That(t, Sum(body, "http_server_request_duration_seconds", map[string]string{"http_route": "/hello"})).Equal(0.0)
	// An unparseable value is skipped rather than failing the scrape.
	assert.That(t, Sum(body, "bad_value", nil)).Equal(0.0)
}

func TestHas(t *testing.T) {
	assert.That(t, Has(body, "http_server_request_duration_seconds_count", map[string]string{"http_route": "/other"})).True()
	assert.That(t, Has(body, "http_server_request_duration_seconds_count", map[string]string{"http_route": "/missing"})).False()
	assert.That(t, Has(body, "http_server_request_duration_seconds_bucket", map[string]string{"http_route": "/hello"})).True()
}
