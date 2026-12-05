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

// Package StarterBatchRedis contributes Redis-backed
// [batch.JobRepository] beans to a Go-Spring application. Blank-importing
// this package registers one JobRepository per entry under
// spring.batch-repository.<name>; each repository reuses the family
// *gredis.Client bean named by its `client` field (provided by a redis starter,
// starter-redigo, under spring.redis.<client>).
//
// This is a Contributor-archetype starter (see starter/DESIGN.md §2.3): it
// exports no port and holds no connection of its own, it merely contributes
// a bean type behind the framework-neutral batch.JobRepository seam. Switching
// the repository backend from Redis to a SQL database is therefore a
// blank-import swap — no business code changes.
//
// The JobRepository bean is named "<impl>.<name>" — here "redis.<name>", the
// config instance's name qualified by this backend — because
// batch.JobRepository is a replaceable seam that more than one backend can
// contribute. A bare instance name would let this backend and a second one
// register the same (name, batch.JobRepository) pair and fail the container's
// start-up duplicate check. See starter/DESIGN.md §2.2.
//
// It is exported as batch.JobRepository, so the batch runner (starter-batch)
// picks it up by interface via spring.batch.repository=<bean name>:
//
//	spring.redis.cache.backend=redigo
//	spring.redis.cache.addr=127.0.0.1:6379
//	spring.batch-repository.jobs.backend=redis
//	spring.batch-repository.jobs.client=cache
//	spring.batch.repository=redis.jobs
package StarterBatchRedis

import (
	"context"

	"go-spring.org/cloud/experimental/batch"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("batch-redis",
		starter.Kind("batch-repository"),
		starter.Claims("${spring.batch-repository}", "redis"),
		starter.Config[Config](),
	)
	gs.Module(gs.OnProperty("spring.batch-repository"), func(r gs.BeanProvider, p flatten.Storage) error {
		// conf.BindByBackend scans the table first and binds ONLY the entries
		// whose `backend` is redis, so an entry owned by another implementation
		// is never validated against this starter's schema.
		claimed, err := conf.BindByBackend[Config](p, "${spring.batch-repository}", "redis")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			// Fail fast: silently defaulting to some arbitrary *gredis.Client
			// would hide a misconfiguration that only surfaces the first time
			// the batch runner tries to persist progress, potentially in
			// production. Refusing to boot is safer.
			if c.Client == "" {
				return errutil.Explain(nil, "batch-redis: instance %q missing required property %q",
					name, "spring.batch-repository."+name+".client")
			}
			log.Debug(context.Background(), log.TagAppDef, "creating batch redis repository", func() []log.Field {
				return []log.Field{
					log.String("name", name),
					log.String("client", c.Client),
					log.String("key_prefix", c.KeyPrefix),
				}
			})
			// TagArg injects the *gredis.Client bean by name — this is the
			// seam that ties the JobRepository to a specific redis instance.
			r.Provide(newRedisRepository,
				gs.IndexArg(1, gs.ValueArg(c)),
				gs.IndexArg(2, gs.TagArg(c.Client))).
				Name(beanQualifier + "." + name).
				Export(gs.As[batch.JobRepository]()).
				Caller(1)
		}
		return nil
	})
}

// beanQualifier names this backend inside the batch.JobRepository seam: a
// repository's bean is "<beanQualifier>.<config name>", matching the gorm and
// registry families' <impl>.<name> shape (starter/DESIGN.md §2.2).
const beanQualifier = "redis"
