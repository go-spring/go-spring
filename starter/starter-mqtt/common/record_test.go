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

package common

import (
	"testing"

	"github.com/eclipse/paho.golang/paho"
	"go-spring.org/stdlib/testing/assert"
)

// UserCarrier is the W3C/traffic carrier: Set replaces the existing key rather
// than appending, so re-injection never produces a duplicate user property.
func TestUserCarrierRoundTrip(t *testing.T) {
	c := NewUserCarrier(&paho.PublishProperties{})
	c.Set("traceparent", "abc")
	assert.String(t, c.Get("traceparent")).Equal("abc")
	assert.Number(t, len(c.Values("traceparent"))).Equal(1)

	c.Set("traceparent", "def")
	assert.Number(t, len(c.props.User)).Equal(1)
	assert.String(t, c.Get("traceparent")).Equal("def")
	assert.Slice(t, c.Keys()).Equal([]string{"traceparent"})
}

// A nil properties pointer is a valid carrier view: extraction on a message
// without properties must not panic.
func TestUserCarrierNilProperties(t *testing.T) {
	c := NewUserCarrier(nil)
	assert.String(t, c.Get("traceparent")).Equal("")
	assert.Number(t, len(c.Keys())).Equal(0)
	assert.Number(t, len(c.Values("traceparent"))).Equal(0)
}

func TestServiceLabelRedactsBroker(t *testing.T) {
	got := ServiceLabel("tcp://u:secret@h:1883")
	assert.String(t, got).Equal("mqtt:tcp://u:xxxxx@h:1883")
}
