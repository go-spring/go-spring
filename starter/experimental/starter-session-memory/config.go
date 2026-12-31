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

package StarterSessionMemory

import "time"

// Config binds one in-process session store under "spring.session.<name>" with
// `backend=memory`. The store lives in this process, so there is no address or
// key space to configure — only how expired sessions are reclaimed. Cookie and
// idle-timeout policy belongs to session.Options and is set by the application
// where it builds its session.Manager; this starter deliberately exposes no
// such keys.
type Config struct {
	// Backend names this instance's implementation; only backend=memory entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'memory'"`

	// CleanInterval is how often a background sweep drops expired sessions. 0
	// (the default) leaves expiry lazy: an expired session is reclaimed the next
	// time a request presents its id, so one that expires and is never read
	// again stays in memory.
	CleanInterval time.Duration `value:"${clean-interval:=0}"`
}
