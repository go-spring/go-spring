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

package inbound

import (
	"testing"

	"go-spring.org/spring/gs"
)

// runtimeProbe is a placeholder bean: its only job is to be constructed with
// the runtime injected, so a test can capture the very instance a server
// starter would receive. It carries no behaviour.
type runtimeProbe struct{}

// TestRuntime_IsTheInjectedBean pins that the composition root is what the
// container hands out: a starter that injects *Runtime gets it with every
// authority and default filled in, and none of the outbound authorities is
// needed to build it.
func TestRuntime_IsTheInjectedBean(t *testing.T) {
	var rt *Runtime

	gs.Configure(func(app gs.App) {
		app.Provide(func(r *Runtime) *runtimeProbe {
			rt = r
			return &runtimeProbe{}
		}).As[gs.Rooter]()
	}).RunTest(t, func(_ *struct{}) {
		if rt == nil {
			t.Fatal("the runtime bean was not injected")
		}
		if rt.Admission == nil || rt.ServerFault == nil {
			t.Fatal("the runtime must expose every authority")
		}
		if rt.Traffic == nil || rt.ServerMetrics == nil {
			t.Fatal("the runtime must carry the traffic convention and the default metrics bean")
		}
	})
}
