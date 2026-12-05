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
	"time"

	"github.com/seata/seata-go/pkg/client"
	"github.com/seata/seata-go/pkg/util/flagext"
)

// Config binds ${spring.transaction.seata}. It names this application to the
// Seata TC and points at one TC cluster; everything else seata-go can tune
// (RM reporting, undo serialization, XA, getty sessions, transport) stays at seata-go's
// own default (flagext.DefaultValues), so this Config is the
// handful of keys an application must decide and no more.
//
// The prefix sits under the shared spring.transaction capability namespace
// (alongside spring.transaction.at / .tcc / .saga), so an application may run
// the in-process coordinators and the Seata client side by side.
type Config struct {
	// Enabled turns the starter's beans on. It defaults to true, so a blank
	// import is enough; set it to false to import the module without
	// contributing beans.
	Enabled bool `value:"${enabled:=true}"`

	// ApplicationID is how the TC addresses this participant in its logs and
	// console; it is required and has no default — the TC must not be told a
	// name the application never chose.
	ApplicationID string `value:"${application-id}" expr:"$ != ''"`

	// TxServiceGroup is the transaction group this application belongs to; the
	// TC resolves it through TCGroup to a cluster. Required.
	TxServiceGroup string `value:"${tx-service-group}" expr:"$ != ''"`

	// TCGroup is the TC cluster name the transaction group maps to (Seata's
	// service.vgroup-mapping). Defaults to Seata's own "default".
	TCGroup string `value:"${tc-group:=default}"`

	// TCAddress is the TC cluster's address list, host:port entries separated
	// by commas (Seata's service.grouplist). Required: the Seata client has a
	// built-in fallback address, which is the wrong default for a cloud
	// deployment, so gs makes the operator state it.
	TCAddress string `value:"${tc-address}" expr:"$ != ''"`

	// TM carries the transaction-coordinator-side knobs an application is
	// likely to tune; see [TMConfig].
	TM TMConfig `value:"${tm:=}"`
}

// TMConfig is the subset of seata-go's client.tm that is worth a kebab key.
type TMConfig struct {
	// CommitRetryCount is how many times the TM retries a global commit the TC
	// did not acknowledge. Defaults to Seata's 3.
	CommitRetryCount int `value:"${commit-retry-count:=3}"`

	// RollbackRetryCount is the same for a global rollback. Defaults to 3.
	RollbackRetryCount int `value:"${rollback-retry-count:=3}"`

	// DefaultGlobalTransactionTimeout bounds a global transaction begun
	// without an explicit timeout. Defaults to Seata's 60s.
	DefaultGlobalTransactionTimeout time.Duration `value:"${default-global-transaction-timeout:=60s}"`
}

// ToSeata translates the bound keys onto a seata-go [client.Config] whose
// every other field carries seata-go's own default — the ones its file
// loader applies through flagext.DefaultValues — so a key gs does not bind
// behaves exactly as it would under seata-go's own configuration.
func (c Config) ToSeata() *client.Config {
	var cfg client.Config
	flagext.DefaultValues(&cfg)
	cfg.Enabled = c.Enabled
	cfg.ApplicationID = c.ApplicationID
	cfg.TxServiceGroup = c.TxServiceGroup
	cfg.ServiceConfig.VgroupMapping = flagext.StringMap{c.TxServiceGroup: c.TCGroup}
	cfg.ServiceConfig.Grouplist = flagext.StringMap{c.TCGroup: c.TCAddress}
	cfg.ClientConfig.TmConfig.CommitRetryCount = c.TM.CommitRetryCount
	cfg.ClientConfig.TmConfig.RollbackRetryCount = c.TM.RollbackRetryCount
	cfg.ClientConfig.TmConfig.DefaultGlobalTransactionTimeout = c.TM.DefaultGlobalTransactionTimeout
	return &cfg
}
