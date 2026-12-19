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

package main

import (
	"context"

	"go-spring.org/cloud/governance/dataplane/outbound"
	gredis "go-spring.org/cloud/redis"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterRedigo "go-spring.org/starter-redigo"
)

// AppConfig carries the example's own "company" external input, bound from the
// config file (${spring.example.*}) onto the Driver bean's constructor param.
type AppConfig struct {
	RedisExtra string `value:"${redis-extra:=none}"`
}

// AnotherRedisDriver is a custom implementation of the Driver interface. It is
// provided as a Driver BEAN, overriding the starter's bundled DefaultDriver.
type AnotherRedisDriver struct {
	// external is company input injected from the config file.
	external string
}

// CreateClient delegates to the standard one-shot assembly; the driver could
// then customize the pool via its public API. The runtime carries the
// container's facilities, applied inside NewClient.
func (d AnotherRedisDriver) CreateClient(ctx context.Context, name string, config StarterRedigo.Config, runtime *outbound.Runtime) (*gredis.Client, error) {
	log.Info(context.Background(), log.TagAppDef, "AnotherRedisDriver::CreateClient", log.String("external", d.external))
	return StarterRedigo.DefaultDriver{}.CreateClient(ctx, name, config, runtime)
}

// This file plays the part a company's adapter would: its own Driver BEAN,
// beside the bundled assembly rather than in place of it. It is one bean, so no
// gs.Module / conf.Bind is needed — the constructor takes a config struct whose
// ${spring.example.*} values the container binds straight from the config file
// at wiring, proving a bean-supplied driver sees config-file input. It is named
// so every pool under spring.redis can cite it in its ${driver} key; the
// starter's DefaultDriver stays registered too, and an entry naming neither
// would be ambiguous.
func init() {
	gs.Provide(func(c AppConfig) StarterRedigo.Driver {
		return AnotherRedisDriver{external: c.RedisExtra}
	}, gs.TagArg("${spring.example}")).Name("another")
}
