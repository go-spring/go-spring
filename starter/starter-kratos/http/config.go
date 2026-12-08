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
package StarterKratosHTTP

import "time"

// Config is the kratos HTTP server's listen and transport settings, bound
// from ${spring.kratos.http.server}. Addr must be explicitly configured;
// the server does not start without it. Network empty means kratos' default
// (tcp); Timeout is the transport's per-request timeout.
type Config struct {
	Addr    string        `value:"${addr}" expr:"$ != ''"`
	Name    string        `value:"${name:=kratos-http}"`
	Network string        `value:"${network:=}"`
	Timeout time.Duration `value:"${timeout:=1s}"`
}
