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

package StarterMQTTProducer

import (
	"strings"
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// Binding runs ConnConfig.Validate through the embedded connection block, so
// custom TLS keys under a TLS scheme with tls.enabled=false fail at bind time
// instead of being silently ignored.
func TestBindRejectsIgnoredCustomTLSKeys(t *testing.T) {
	p := flatten.NewProperties(map[string]string{
		"spring.messaging.publisher.main.backend":     "mqtt",
		"spring.messaging.publisher.main.broker":      "tls://127.0.0.1:8883",
		"spring.messaging.publisher.main.tls.ca-file": "ca.pem",
	})
	_, err := conf.BindByBackend[PublisherConfig](p, "${spring.messaging.publisher}", "mqtt")
	if err == nil {
		t.Fatal("binding accepted tls.ca-file with tls.enabled=false under a TLS scheme")
	}
	if !strings.Contains(err.Error(), "ignores the custom tls keys") {
		t.Fatalf("error = %v, want the tls.enabled=false contradiction", err)
	}
}

// keepAliveKeys is one valid ${spring.messaging.publisher} entry; the test adds
// keep-alive to it.
func keepAliveKeys(keepAlive string) map[string]string {
	return map[string]string{
		"spring.messaging.publisher.main.backend":    "mqtt",
		"spring.messaging.publisher.main.broker":     "tcp://127.0.0.1:1883",
		"spring.messaging.publisher.main.keep-alive": keepAlive,
	}
}

// TestBindChecksKeepAliveRange: keep-alive travels as a 16-bit count of
// seconds, so a negative value or one past 65535s would wrap to another
// interval. Binding refuses both; 0 (no keep-alive) and the default still bind.
func TestBindChecksKeepAliveRange(t *testing.T) {
	for _, bad := range []string{"-1s", "65536s"} {
		p := flatten.NewProperties(keepAliveKeys(bad))
		_, err := conf.BindByBackend[PublisherConfig](p, "${spring.messaging.publisher}", "mqtt")
		assert.Error(t, err).Matches("ConnConfig.KeepAlive")
	}
	cases := map[string]float64{"0": 0, "30s": 30}
	for value, seconds := range cases {
		p := flatten.NewProperties(keepAliveKeys(value))
		m, err := conf.BindByBackend[PublisherConfig](p, "${spring.messaging.publisher}", "mqtt")
		assert.That(t, err).Nil()
		assert.Number(t, m["main"].KeepAlive.Seconds()).Equal(seconds)
	}
}
