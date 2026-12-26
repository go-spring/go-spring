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

package StarterTransactionSeataGorm

import (
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// bindConfig binds one datasource entry the way the container would bind
// ${spring.transaction.seata.datasource.<name>}: the same keys a
// `spring.gorm` entry with `backend=mysql` takes. The connection keys are always supplied
// unless the test is about their absence.
func bindConfig(t *testing.T, props map[string]any) (Config, error) {
	t.Helper()
	if _, ok := props["addr"]; !ok {
		props["addr"] = "127.0.0.1:3306"
	}
	if _, ok := props["db"]; !ok {
		props["db"] = "order"
	}
	if _, ok := props["user"]; !ok {
		props["user"] = "root"
	}
	p := flatten.MapProperties(props)
	var c Config
	err := conf.Bind(p, &c)
	return c, err
}

// TestConfig_BindSharesTheMysqlKeys pins that a Seata datasource is configured
// with the gorm-mysql vocabulary: the same required keys, the same DSN.
func TestConfig_BindSharesTheMysqlKeys(t *testing.T) {
	c, err := bindConfig(t, map[string]any{"password": "secret", "charset": "utf8mb4", "parse-time": true})
	assert.Error(t, err).Nil()
	assert.That(t, c.DSN()).Equal("root:secret@tcp(127.0.0.1:3306)/order?charset=utf8mb4&parseTime=true")
}

// TestConfig_RejectsTLSAndDiscovery proves the boundary: seata-go's AT driver
// wraps the plain go-sql-driver connector and bypasses the TLS registration
// and the discovery dialer a `spring.gorm` entry with `backend=mysql` may configure, so those
// keys are refused at bind time rather than silently ignored.
func TestConfig_RejectsTLSAndDiscovery(t *testing.T) {
	_, err := bindConfig(t, map[string]any{"tls.enabled": "true"})
	assert.Error(t, err).NotNil()

	_, err = bindConfig(t, map[string]any{"service-name": "order-mysql"})
	assert.Error(t, err).NotNil()

	_, err = bindConfig(t, map[string]any{"addr": "", "password": "secret"})
	assert.Error(t, err).Matches("addr must be set")
}
