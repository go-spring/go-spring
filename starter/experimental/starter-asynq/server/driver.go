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

// driver.go is the server direction's construction seam: the Driver interface
// and the bundled DefaultDriver, which builds the RedisConnOpt from Config. A
// company replaces only this side's driver when it needs its own assembly.

package StarterAsynqServer

import (
	"context"

	"github.com/hibiken/asynq"
	"go-spring.org/starter-asynq/common"
)

// Driver builds the Redis connection options for one server instance. It is a
// CONTAINER BEAN: the starter registers the bundled [DefaultDriver]
// unconditionally, and a company or umbrella starter may provide its own
// Driver bean (its constructor returns StarterAsynqServer.) — the entry's
// ${driver} key decides which one assembles an instance. A custom driver is a
// bean, so it may inject the configuration/beans it needs — e.g. company
// config bound from a properties file at wiring time.
//
// Per-instance differences are expressed through [Config]. This is the single
// extension point for customizing the Redis dial (e.g. a sentinel topology the
// default URI form cannot express).
type Driver interface {
	RedisConnOpt(ctx context.Context, config Config) (asynq.RedisConnOpt, error)
}

// DefaultDriver builds the standard host:port RedisConnOpt.
type DefaultDriver struct{}

// RedisConnOpt builds the Redis connection options from Config through the
// direction-neutral helper.
func (DefaultDriver) RedisConnOpt(_ context.Context, config Config) (asynq.RedisConnOpt, error) {
	return common.RedisConnOpt(config.ConnConfig)
}
