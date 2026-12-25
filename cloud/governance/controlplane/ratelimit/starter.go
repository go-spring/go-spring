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

package ratelimit

import (
	"go-spring.org/cloud/actuator/refresh"
	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/spring/gs"
)

// This package registers the rate-limit root's own beans: the default source
// and the center. The source is INJECTED, not configured here; with no source
// bean the default below arms the center with an empty document. Exactly one
// Source[resilience.RateLimitSettings] must exist; gs rejects the ambiguous
// injection.
func init() {
	gs.Provide(func() source.Source[resilience.RateLimitSettings] {
		return source.NewPushSource(resilience.RateLimitSettings{}, "default")
	}).Condition(gs.OnMissingBean[source.Source[resilience.RateLimitSettings]]()).Caller(1)

	gs.Provide(func(cp *gs.ContextProvider, mgr *resilience.Manager,
		src source.Source[resilience.RateLimitSettings]) (*Center, error) {
		return NewCenter(cp.Context, mgr, src)
	}).
		Name("rateLimitCenter").
		As[gs.Rooter]().As[source.Reporter]().
		Caller(1)

	// Export the center under the actuator's unified refresh contract so
	// /refresh lists this root beside every other refreshed item. The center
	// keeps its own report; this bean only projects it.
	gs.Provide(func(c *Center) refresh.Reporter {
		return refresh.ReporterFunc(func() []refresh.Report {
			r := c.Status()
			return []refresh.Report{{
				Item: r.Root, Source: r.Source, Version: r.Applied,
				State: refresh.State(r.State), Error: r.Error, At: r.At,
			}}
		})
	}).Name("rateLimitRefreshReporter")
}
