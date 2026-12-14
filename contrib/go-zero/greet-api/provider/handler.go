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
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

func init() {
	// starter-go-zero/rest registers no route: this package provides the
	// RegisterFunc that mounts them. It is a bean, so it injects the logic.
	gs.Provide(func(l *GreetLogic) StarterGoZeroREST.RegisterFunc {
		return func(_ string, s *rest.Server) error {
			RegisterHandlers(s, &ServiceContext{Logic: l})
			return nil
		}
	}).Caller(1)
}
