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

package StarterAsynqServer

import (
	"context"

	"github.com/hibiken/asynq"
	"go-spring.org/cloud/actuator/health"
	"go-spring.org/starter-asynq/common"
)

// newHealth builds this instance's health indicator: Redis's own PING through
// a fresh client built from connOpt. The name is prefixed by the direction so
// two instances — or both directions in one process — never collide.
func newHealth(name string, connOpt asynq.RedisConnOpt) *health.Indicator {
	return &health.Indicator{
		Name: "asynq-server:" + name,
		Probe: func(ctx context.Context) error {
			return common.Ping(ctx, connOpt, name)
		},
	}
}
