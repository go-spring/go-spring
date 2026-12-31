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
	"context"

	"github.com/seata/seata-go/pkg/datasource/sql"
	execconfig "github.com/seata/seata-go/pkg/datasource/sql/exec/config"
	remoteconfig "github.com/seata/seata-go/pkg/remoting/config"
	"github.com/seata/seata-go/pkg/remoting/getty"
	rmclient "github.com/seata/seata-go/pkg/remoting/processor/client"
	"github.com/seata/seata-go/pkg/rm"
	"github.com/seata/seata-go/pkg/rm/tcc"
	"github.com/seata/seata-go/pkg/tm"
	seatalog "github.com/seata/seata-go/pkg/util/log"
	"go-spring.org/log"
)

// Client is the process-wide Seata client: the TM that begins, commits and
// rolls back global transactions, the RM that registers branches and answers
// the TC's branch commits/rollbacks, and the AT/XA drivers that intercept
// SQL. seata-go keeps all of that in package-level state initialised exactly
// once, so there is one Client per process and its construction IS the init:
// by the time the bean exists, every seata-go package an application calls
// (tm.WithGlobalTx, the seata-at-mysql driver, tcc.NewTCCServiceProxy) is
// ready. The TM/RM remoting connects lazily — getty dials on first request —
// so with this starter alone (and no TCC resource) an unreachable TC surfaces
// on the first global transaction. An AT datasource (starter-transaction-seata-gorm)
// and a TCC resource (registered by this starter's gs.Runner) are different:
// both contact the TC during startup, so there the TC must be up at startup and
// its absence fails construction or the Run.
//
// Business code never holds a Client: the starter exports it as a gs.Rooter so
// the container constructs it at startup (its constructor is the init), and
// the seata-go packages are used directly:
//
//	err := tm.WithGlobalTx(ctx, &tm.GtxConfig{Name: "PlaceOrder", Timeout: time.Minute}, func(ctx context.Context) error {
//		return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { ... })
//	})
type Client struct{}

// newClient initialises seata-go from the bound configuration. It mirrors
// seata-go's own client.initRmClient/initTmClient/initDatasource sequence with
// the exported pieces, because its loader only accepts a file path and gs
// configuration is bound, not loaded. The order is seata-go's: remoting
// first (every later step registers a processor or resource on it), then RM,
// then TCC and the AT/XA resource managers, then TM, then the SQL drivers.
// Every step is idempotent through seata-go's own sync.Once.
//
// dubbo's integration.Init is left out on purpose: it installs a filter in
// dubbo-go's global registry, which is that starter's business, not gs's.
func newClient(ctx context.Context, c Config) (*Client, error) {
	cfg := c.ToSeata()
	log.Info(ctx, log.TagAppDef, "seata client init",
		log.String("application_id", cfg.ApplicationID),
		log.String("tx_service_group", cfg.TxServiceGroup))

	seatalog.Init()
	getty.InitRpcClient(&cfg.GettyConfig, &remoteconfig.SeataConfig{
		ApplicationID:        cfg.ApplicationID,
		TxServiceGroup:       cfg.TxServiceGroup,
		ServiceVgroupMapping: cfg.ServiceConfig.VgroupMapping,
		ServiceGrouplist:     cfg.ServiceConfig.Grouplist,
		LoadBalanceType:      cfg.GettyConfig.LoadBalanceType,
	})
	rm.InitRm(rm.RmConfig{
		Config:         cfg.ClientConfig.RmConfig,
		ApplicationID:  cfg.ApplicationID,
		TxServiceGroup: cfg.TxServiceGroup,
	})
	execconfig.Init(cfg.ClientConfig.RmConfig.LockConfig)
	rmclient.RegisterProcessor()
	tcc.InitTCC()
	sql.InitAT(cfg.ClientConfig.UndoConfig, cfg.AsyncWorkerConfig)
	sql.InitXA(cfg.ClientConfig.XaConfig)
	tm.InitTm(cfg.ClientConfig.TmConfig)
	sql.Init()
	return &Client{}, nil
}
