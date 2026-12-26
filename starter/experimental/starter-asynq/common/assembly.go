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

// assembly.go holds the direction-neutral helpers both sides compose: the
// Redis connection options each direction's DefaultDriver builds from
// ConnConfig, and the Redis reachability probe behind the health indicator.
// The Driver interface and its default implementation belong to client and
// server — a company may replace either side independently — but neither side
// re-implements how a Redis connection is assembled.

package common

import (
	"context"
	"crypto/tls"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
	"go-spring.org/stdlib/errutil"
)

// RedisConnOpt builds the standard host:port RedisConnOpt from ConnConfig. TLS
// is enabled only when requested (security shared block); asynq's URI form
// otherwise matches the plain host:port dial.
func RedisConnOpt(c ConnConfig) (asynq.RedisConnOpt, error) {
	if c.TLS.Enabled {
		cfg, err := c.TLS.BuildClient()
		if err != nil {
			return nil, errutil.Explain(err, "asynq: build tls config")
		}
		cfg.ServerName = c.TLS.ServerName
		return &asynq.RedisClientOpt{
			Addr:     c.Addr,
			Username: c.Username,
			Password: c.Password,
			DB:       c.DB,
			TLSConfig: &tls.Config{
				ServerName:         cfg.ServerName,
				InsecureSkipVerify: c.TLS.InsecureSkipVerify,
				RootCAs:            cfg.RootCAs,
				Certificates:       cfg.Certificates,
			},
		}, nil
	}
	return asynq.RedisClientOpt{
		Addr:     c.Addr,
		Username: c.Username,
		Password: c.Password,
		DB:       c.DB,
	}, nil
}

// Ping sends Redis's own PING through a fresh client built from connOpt, so it
// verifies reachability without coupling to the producer/worker lifecycle and
// without depending on any asynq queue having been registered. owner is the
// instance name used in the error when the driver returns a client that is not
// a redis.UniversalClient.
func Ping(ctx context.Context, connOpt asynq.RedisConnOpt, owner string) error {
	rc, ok := connOpt.MakeRedisClient().(redis.UniversalClient)
	if !ok {
		return errutil.Explain(nil, "asynq: redis client for %q does not implement redis.UniversalClient", owner)
	}
	defer rc.Close()
	return rc.Ping(ctx).Err()
}
