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

package cache

import (
	"go-spring.org/spring/gs"
)

// This package's default [Observer] bean. Like the traffic propagator, it is a
// default rather than an override: an application that contributes its own
// Observer bean takes precedence, and the container holds exactly one.
func init() {
	gs.Provide(NewOTelObserver).Name("cache.observer").Condition(gs.OnMissingBean[Observer]())
}
