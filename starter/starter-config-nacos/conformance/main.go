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

// Command conformance is a long-running config probe: it binds a typed dynamic
// value and prints it every 500ms, so an external script can publish valid,
// invalid, or deleted documents and observe the refresh semantics.
package main

import (
	"context"
	"fmt"
	"time"

	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-config-nacos"
)

type probe struct {
	Message gs.Dync[int] `value:"${demo.message:=0}"`
}

func newProbe() *probe { return &probe{} }

func (p *probe) Run(context.Context) error {
	go func() {
		tk := time.NewTicker(500 * time.Millisecond)
		defer tk.Stop()
		for range tk.C {
			fmt.Printf("VALUE=%d\n", p.Message.Value())
		}
	}()
	return nil
}

func main() {
	gs.Provide(newProbe).As[gs.Runner]()
	gs.Run()
}
