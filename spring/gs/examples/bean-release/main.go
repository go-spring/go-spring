/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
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
	"fmt"
	"os"
	"runtime"
	"time"

	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
)

// Probe is a plain bean whose definition is tracked by the smoke check.
type Probe struct{}

// released is closed by the runtime once the probe's BeanDefinition has
// become unreachable and been collected.
var released = make(chan struct{})

func init() {
	b := gs.Provide(&Probe{}).Name("release-probe")
	runtime.AddCleanup(b, func(string) { close(released) }, "release-probe")
}

func main() {
	smoke.Run(runTest, "")
}

// runTest polls until the probe's BeanDefinition is released. Once the
// container is refreshed it drops every bean definition, both from the global
// registry and from the container itself, so the probe's definition must become
// unreachable and be collected. Exits non-zero if it is still alive after the
// deadline.
func runTest(ctx context.Context) {
	deadline := time.Now().Add(10 * time.Second)
	for {
		runtime.GC()
		select {
		case <-released:
			fmt.Println("SMOKE OK: bean definition released after refresh")
			return
		default:
		}
		if time.Now().After(deadline) {
			fmt.Fprintln(os.Stderr, "bean definition still alive after refresh")
			os.Exit(1)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
