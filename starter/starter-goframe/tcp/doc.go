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

// Package StarterGoFrameTCP registers goframe raw-TCP servers as Go-Spring
// starter beans. Each "${spring.goframe-tcp.<name>}" entry becomes one [Server]
// bean exported as a gs.Server. The starter builds the *gtcp.Server from
// [Config]; the application supplies a [RegisterFunc] bean that binds its
// handler:
//
//	gs.Provide(func() StarterGoFrameTCP.RegisterFunc {
//		return func(name string, s *StarterGoFrameTCP.Server) error {
//			s.TCP().SetHandler(func(conn *gtcp.Conn) { ... })
//			return nil
//		}
//	})
//
// Without a RegisterFunc bean the starter creates no server. When several
// RegisterFunc beans coexist, each entry names the one it uses via its
// ${register-func} key; an empty key is fine only while a single bean exists.
//
// Do not add policy here: the application's RegisterFunc owns it.
package StarterGoFrameTCP
