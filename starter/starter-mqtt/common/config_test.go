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
	"strings"
	"testing"

	"go-spring.org/cloud/security"
)

func TestConnConfigValidateAcceptsConsistentTLSModes(t *testing.T) {
	cases := []ConnConfig{
		{}, // defaults-only struct: Validate must be safe before binding
		{Broker: "tcp://127.0.0.1:1883"},
		{Broker: "mqtt://127.0.0.1:1883"},
		{Broker: "MQTT://127.0.0.1:1883"},
		{Broker: "//127.0.0.1:1883"},
		{Broker: "ws://127.0.0.1:80"},
		{Broker: "ssl://127.0.0.1:8883"},
		{Broker: "wss://127.0.0.1:443"},
		{Broker: "tls://127.0.0.1:8883", TLS: security.TLSConfig{Enabled: true, CAFile: "ca.pem"}},
		{Broker: "tcps://127.0.0.1:8883", TLS: security.TLSConfig{Enabled: true, InsecureSkipVerify: true}},
	}
	for _, c := range cases {
		if err := c.Validate(); err != nil {
			t.Errorf("broker=%q tls=%+v: unexpected error: %v", c.Broker, c.TLS, err)
		}
	}
}

func TestConnConfigValidateRejectsContradictions(t *testing.T) {
	cases := []struct {
		name string
		c    ConnConfig
		want string
	}{
		{
			name: "plaintext scheme with tls enabled",
			c:    ConnConfig{Broker: "tcp://127.0.0.1:1883", TLS: security.TLSConfig{Enabled: true}},
			want: "adds no TLS",
		},
		{
			name: "mqtt scheme with tls enabled",
			c:    ConnConfig{Broker: "mqtt://127.0.0.1:1883", TLS: security.TLSConfig{Enabled: true}},
			want: "adds no TLS",
		},
		{
			name: "no scheme with tls enabled",
			c:    ConnConfig{Broker: "//127.0.0.1:1883", TLS: security.TLSConfig{Enabled: true}},
			want: "adds no TLS",
		},
		{
			name: "ws scheme with tls enabled",
			c:    ConnConfig{Broker: "ws://127.0.0.1:80", TLS: security.TLSConfig{Enabled: true}},
			want: "adds no TLS",
		},
		{
			name: "tls scheme with ca-file but tls disabled",
			c:    ConnConfig{Broker: "ssl://127.0.0.1:8883", TLS: security.TLSConfig{CAFile: "ca.pem"}},
			want: "ignores the custom tls keys",
		},
		{
			name: "tls scheme with cert/key but tls disabled",
			c: ConnConfig{
				Broker: "tls://127.0.0.1:8883",
				TLS:    security.TLSConfig{CertFile: "c.pem", KeyFile: "k.pem"},
			},
			want: "ignores the custom tls keys",
		},
		{
			name: "wss scheme with server-name but tls disabled",
			c:    ConnConfig{Broker: "wss://127.0.0.1:443", TLS: security.TLSConfig{ServerName: "mqtt.internal"}},
			want: "ignores the custom tls keys",
		},
		{
			name: "tls scheme with insecure-skip-verify but tls disabled",
			c:    ConnConfig{Broker: "mqtts://127.0.0.1:8883", TLS: security.TLSConfig{InsecureSkipVerify: true}},
			want: "ignores the custom tls keys",
		},
		{
			name: "unsupported scheme",
			c:    ConnConfig{Broker: "http://127.0.0.1:8080"},
			want: "unsupported broker scheme",
		},
		{
			name: "malformed url",
			c:    ConnConfig{Broker: "tcp://[::1"},
			want: "parse broker url",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.c.Validate()
			if err == nil {
				t.Fatalf("Validate() = nil, want error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate() = %q, want substring %q", err, tc.want)
			}
		})
	}
}

// A broker URL may carry credentials; validation errors must not leak them.
func TestConnConfigValidateRedactsBrokerCredentials(t *testing.T) {
	c := ConnConfig{Broker: "tcp://user:secret@127.0.0.1:1883", TLS: security.TLSConfig{Enabled: true}}
	err := c.Validate()
	if err == nil {
		t.Fatal("Validate() = nil, want error")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("Validate() leaked broker credentials: %q", err)
	}
}
