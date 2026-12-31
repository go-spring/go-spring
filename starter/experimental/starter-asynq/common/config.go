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

// config.go holds the connection block both direction starters embed, by
// property name: the outbound (client) and inbound (server) sides never share
// a bean, but they connect to Redis over these same keys.

// Package common holds what the Asynq client and server starters share: the
// Redis connection block both directions embed and the helpers that turn it
// into a connection. It declares no init() and registers no bean, so importing
// it alone is inert.
//
// [ConnConfig] binds the keys addr, username, password, db and tls under an
// instance's prefix. [RedisConnOpt] turns it into an asynq.RedisConnOpt,
// enabling TLS only when requested, and [Ping] sends Redis's own PING through a
// fresh client built from those options, which is the probe behind both
// starters' health indicators. The Driver seam stays with each direction.
package common

import "go-spring.org/cloud/security"

// ConnConfig is the connection-level half shared, by property name, by the
// outbound (client) and inbound (server) sides. The two sides never share a
// bean: each declared instance builds its own connection over these keys.
type ConnConfig struct {
	// Addr is the Redis server address, "host:port". Required.
	Addr string `value:"${addr}" expr:"$ != ''"`

	// Username / Password authenticate against Redis ACL. Both optional.
	Username string `value:"${username:=}"`
	Password string `value:"${password:=}"`

	// DB is the Redis database index (default 0).
	DB int `value:"${db:=0}"`

	// TLS configures client-to-Redis TLS (security shared block).
	TLS security.TLSConfig `value:"${tls}"`
}
