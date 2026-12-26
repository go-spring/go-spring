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

package connpool

import (
	"go-spring.org/spring/gs"
)

// The package's default [Observer] bean: an application that reports
// pools through another system contributes its own Observer and takes
// precedence. It is named explicitly: admission registers its own default
// observer, and both export as gs.PreStopper, so two beans called
// NewOTelObserver would collide in a process that links the two.
func init() {
	gs.Provide(NewOTelObserver).As[Observer]().As[gs.PreStopper]().Name("connpool.observer").
		Condition(gs.OnMissingBean[Observer]()).Caller(1)
}
