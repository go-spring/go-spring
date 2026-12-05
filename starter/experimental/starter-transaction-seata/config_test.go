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

package StarterTransactionSeata

import (
	"testing"
	"time"

	"github.com/seata/seata-go/pkg/client"
	"github.com/seata/seata-go/pkg/util/flagext"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// bindConfig binds a Config from flat dotted properties the way the container
// would bind ${spring.transaction.seata}, so tests exercise the same value-tag
// defaults and validation production sees. The identity keys are always
// supplied unless the test is about their absence.
func bindConfig(t *testing.T, props map[string]any) (Config, error) {
	t.Helper()
	if _, ok := props["application-id"]; !ok {
		props["application-id"] = "order-svc"
	}
	if _, ok := props["tx-service-group"]; !ok {
		props["tx-service-group"] = "order_tx_group"
	}
	if _, ok := props["tc-address"]; !ok {
		props["tc-address"] = "127.0.0.1:8091"
	}
	p := flatten.NewPropertiesStorage(flatten.MapProperties(props))
	var c Config
	err := conf.Bind(p, &c)
	return c, err
}

// TestConfig_BindDefaults pins the zero-configuration shape beyond the three
// identity keys: enabled, one TC cluster named "default", Seata's own TM retry
// counts and the 60s global-transaction timeout.
func TestConfig_BindDefaults(t *testing.T) {
	c, err := bindConfig(t, map[string]any{})
	assert.Error(t, err).Nil()

	assert.That(t, c.Enabled).True()
	assert.That(t, c.TCGroup).Equal("default")
	assert.That(t, c.TM.CommitRetryCount).Equal(3)
	assert.That(t, c.TM.RollbackRetryCount).Equal(3)
	assert.That(t, c.TM.DefaultGlobalTransactionTimeout).Equal(60 * time.Second)
}

// TestConfig_BindRequiresIdentity proves the format boundary: each of the
// three identity keys is mandatory on its own, so a missing one fails binding
// before any client is built.
func TestConfig_BindRequiresIdentity(t *testing.T) {
	for _, key := range []string{"application-id", "tx-service-group", "tc-address"} {
		_, err := bindConfig(t, map[string]any{key: ""})
		assert.Error(t, err).NotNil()
	}
}

// TestConfig_ToSeata proves the translation onto seata-go's own Config: the
// defaults seata-go would apply through its flag registration are kept (the
// rm/undo/xa sub-configs are untouched), and the bound values land on the
// fields its init sequence reads — identity, the one vgroup → TC cluster
// mapping, the cluster address, and the TM retry counts.
func TestConfig_ToSeata(t *testing.T) {
	c, err := bindConfig(t, map[string]any{
		"application-id":                        "stock-svc",
		"tx-service-group":                      "stock_tx_group",
		"tc-group":                              "prod-tc",
		"tc-address":                            "10.0.0.1:8091,10.0.0.2:8091",
		"tm.commit-retry-count":                 5,
		"tm.default-global-transaction-timeout": "30s",
	})
	assert.Error(t, err).Nil()

	var def client.Config
	flagext.DefaultValues(&def)
	got := c.ToSeata()

	assert.That(t, got.ApplicationID).Equal("stock-svc")
	assert.That(t, got.TxServiceGroup).Equal("stock_tx_group")
	assert.That(t, got.ServiceConfig.VgroupMapping["stock_tx_group"]).Equal("prod-tc")
	assert.That(t, got.ServiceConfig.Grouplist["prod-tc"]).Equal("10.0.0.1:8091,10.0.0.2:8091")
	assert.That(t, got.ClientConfig.TmConfig.CommitRetryCount).Equal(5)
	assert.That(t, got.ClientConfig.TmConfig.DefaultGlobalTransactionTimeout).Equal(30 * time.Second)
	// seata-go's own defaults survive the translation for everything gs does not bind.
	assert.That(t, got.ClientConfig.RmConfig).Equal(def.ClientConfig.RmConfig)
	assert.That(t, got.ClientConfig.UndoConfig).Equal(def.ClientConfig.UndoConfig)
	assert.That(t, got.Enabled).Equal(def.Enabled)
}
