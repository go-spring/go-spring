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
	mysqlstarter "go-spring.org/starter-gorm-mysql"
	"go-spring.org/stdlib/errutil"
)

// Config binds one entry under ${spring.transaction.seata.datasource}. It is
// a `spring.gorm` entry with `backend=mysql` — the same connection, pool, ping and health keys,
// the same DSN — so moving a datasource under Seata AT is a change of prefix,
// not of vocabulary. What the Seata driver cannot honour is refused at bind
// time (see [Config.Validate]).
type Config struct {
	mysqlstarter.Config
}

// Validate is the cross-field boundary conf.Bind runs after the single-field
// expressions: seata-go's AT driver wraps go-sql-driver's own connector with
// the DSN alone, so the two addressing features a gorm-mysql entry may declare
// — a registered TLS config and a service-discovery dialer — never reach the
// connection. They are rejected here rather than accepted and ignored.
func (c Config) Validate() error {
	if c.Addr == "" {
		return errutil.Explain(nil, "seata datasource: addr must be set")
	}
	if c.TLS.Enabled {
		return errutil.Explain(nil, "seata datasource: tls is not supported by the seata-at-mysql driver")
	}
	if c.ServiceName != "" {
		return errutil.Explain(nil, "seata datasource: service-name is not supported by the seata-at-mysql driver; use addr")
	}
	return nil
}
