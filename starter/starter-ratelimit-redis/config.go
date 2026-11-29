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

package StarterRatelimitRedis

// Config binds ${spring.redis-ratelimit}, this starter's block. The family name
// says both the capability (rate limiting) and the implementation (Redis) and
// fixes the single instance: the process has one shared counter store — the
// strategy governance rules select by kind. The only setting is the connection
// it counts through; the starter carries no Redis connection details of its own,
// it reuses a *gredis.Client bean registered by starter-redigo.
//
// The rate-limit knobs (rate-limit/burst/algorithm/window/rate-limit-max-wait)
// are NOT here: they are fields of ratelimit.Policy, configured per service on
// the governance rule document, and read by the executor that spends the
// budget.
type Config struct {
	// Client names the *gredis.Client bean whose Redis instance backs the
	// shared counters. The bean is provided by starter-redigo under
	// spring.redis.<Client>. The key is required: an empty value is
	// a fail-fast wiring error, since silently defaulting would hide a
	// misconfiguration until the first protected call.
	Client string `value:"${client}" expr:"$ != ''"`
}
