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

// assembly.go holds the direction-neutral construction helpers each
// direction's Driver composes. The Driver interface and its default
// implementation belong to producer and consumer — a company may replace either
// side independently — but neither side re-implements the shared checks.

package common

import (
	"context"

	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// Prepare runs the steps shared by both directions before the SDK object is
// built: the construction log and the credential-pair check. It returns the log
// context the success line should carry. It never probes: the startup probe is
// owned by the direction bean, which runs it after the driver has returned the
// complete client.
func Prepare(ctx context.Context, name string, c ConnConfig) (context.Context, error) {
	cctx := log.WithFields(ctx, log.Strings("name_servers", c.NameServers))
	log.Debug(cctx, log.TagAppDef, "creating rocketmq connection", func() []log.Field {
		return []log.Field{log.String("name", name)}
	})
	if (c.AccessKey == "") != (c.SecretKey == "") {
		return nil, errutil.Explain(nil, "rocketmq access-key and secret-key must be set together (instance %s)", name)
	}
	return cctx, nil
}
