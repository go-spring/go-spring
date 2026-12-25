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

// driver.go is the "construction seam" of this starter: the Driver interface
// + the bundled DefaultDriver, which builds the shared RedisConnOpt from
// Config. It mirrors the other client starters' driver.go.

package StarterAsynq

import (
	"context"
	"crypto/tls"

	"github.com/hibiken/asynq"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
)

// Driver builds the Redis connection options for one instance. It is a CONTAINER
// BEAN: the starter registers the bundled [DefaultDriver] unconditionally, and a
// company or umbrella starter may provide its own Driver bean (its constructor
// returns StarterAsynq.Driver) — the entry's ${driver} key decides which one
// assembles an instance. A custom driver is a bean, so it may inject the
// configuration/beans it needs — e.g. company config bound from a properties
// file at wiring time.
//
// Every instance (its producer Client and, when enabled, worker Server) is built
// through the Driver bean its ${driver} key selects, and per-instance
// differences are expressed through [Config]. It is the single extension point
// for customizing the Redis dial (e.g. a sentinel topology the default URI form
// cannot express).
type Driver interface {
	RedisConnOpt(ctx context.Context, config Config) (asynq.RedisConnOpt, error)
}

// DefaultDriver builds the standard host:port RedisConnOpt.
type DefaultDriver struct{}

// RedisConnOpt builds the Redis connection options from Config. TLS is
// enabled only when requested (security shared block); asynq's URI form
// otherwise matches the plain host:port dial.
func (DefaultDriver) RedisConnOpt(ctx context.Context, config Config) (asynq.RedisConnOpt, error) {
	if config.TLS.Enabled {
		cfg, err := config.TLS.BuildClient()
		if err != nil {
			return nil, errutil.Explain(err, "asynq: build tls config")
		}
		cfg.ServerName = config.TLS.ServerName
		return &asynq.RedisClientOpt{
			Addr:     config.Addr,
			Username: config.Username,
			Password: config.Password,
			DB:       config.DB,
			TLSConfig: &tls.Config{
				ServerName:         cfg.ServerName,
				InsecureSkipVerify: config.TLS.InsecureSkipVerify,
				RootCAs:            cfg.RootCAs,
				Certificates:       cfg.Certificates,
			},
		}, nil
	}
	return asynq.RedisClientOpt{
		Addr:     config.Addr,
		Username: config.Username,
		Password: config.Password,
		DB:       config.DB,
	}, nil
}

// ensure security stays referenced for the doc comment.
var _ = security.TLSConfig{}
