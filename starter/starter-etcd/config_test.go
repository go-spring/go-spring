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

package StarterEtcd

import (
	"testing"
	"time"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestSettingsBindFlatWhenEmbedded pins the contract every capability starter
// relies on: an ANONYMOUS embedding keeps the connection keys at the enclosing
// block's level — no extra `etcd.` segment appears — and the capability's own
// key (`ttl` here) binds beside them.
func TestSettingsBindFlatWhenEmbedded(t *testing.T) {
	type capabilityConfig struct {
		Settings
		TTL time.Duration `value:"${ttl:=15s}"`
	}

	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"endpoints":    "127.0.0.1:2379",
		"username":     "u",
		"password":     "p",
		"dial-timeout": "3s",
		"tls.enabled":  "true",
		"ttl":          "30s",
	}))
	var c capabilityConfig
	assert.That(t, conf.Bind(p, &c)).Nil()

	assert.Slice(t, c.Endpoints).Equal([]string{"127.0.0.1:2379"})
	assert.String(t, c.Username).Equal("u")
	assert.String(t, c.Password).Equal("p")
	assert.Number(t, int64(c.DialTimeout)).Equal(int64(3 * time.Second))
	assert.That(t, c.TLS.Enabled).True()
	assert.Number(t, int64(c.TTL)).Equal(int64(30 * time.Second))
}

// TestSettingsRequiresEndpoints pins the one required field: an empty list is a
// binding error, so a block that forgot its cluster address never boots.
func TestSettingsRequiresEndpoints(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{}))
	var c struct{ Settings }
	assert.Error(t, conf.Bind(p, &c)).Matches("endpoints")
}
