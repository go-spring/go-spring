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

package starters

import (
	"strings"
	"testing"

	"go-spring.org/spring/gs"

	// Blank imports activate each starter's init(): the component and module
	// registration lives there, and this table asserts all of them.
	_ "go-spring.org/starter-goframe/grpc"
	_ "go-spring.org/starter-goframe/http"
	_ "go-spring.org/starter-goframe/tcp"
	_ "go-spring.org/starter-goframe/ws"
	_ "go-spring.org/starter-kratos/grpc"
	_ "go-spring.org/starter-kratos/http"
	_ "go-spring.org/starter-kratos/ws"
)

// TestRegisterFuncIsRequired is the contract every server starter shares: once
// the framework family is configured, startup fails without a RegisterFunc
// instead of silently serving nothing.
func TestRegisterFuncIsRequired(t *testing.T) {
	cases := []struct {
		name string
		key  string
	}{
		{"go-zero/rest", "spring.go-zero-rest.addr"},
		{"go-zero/zrpc", "spring.go-zero-zrpc.addr"},
		{"kitex", "spring.kitex.addr"},
		{"kratos/grpc", "spring.kratos-grpc.api.addr"},
		{"kratos/http", "spring.kratos-http.api.addr"},
		{"kratos/ws", "spring.kratos-ws.api.addr"},
		{"goframe/grpc", "spring.goframe-grpc.api.addr"},
		{"goframe/http", "spring.goframe-http.api.addr"},
		{"goframe/tcp", "spring.goframe-tcp.api.addr"},
		{"goframe/ws", "spring.goframe-ws.api.addr"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := gs.Configure(func(app gs.App) {
				app.Property(c.key, "127.0.0.1:0")
			}).Validate()
			if err == nil || !strings.Contains(err.Error(), "RegisterFunc") {
				t.Fatalf("Validate() = %v, want an error naming RegisterFunc", err)
			}
		})
	}
}

// TestNoConfigRegistersNoServer is the other half of the same contract: a
// process that does not configure the family at all must not fail, because the
// starter module is inactive and contributes no bean.
func TestNoConfigRegistersNoServer(t *testing.T) {
	if err := gs.Configure(func(gs.App) {}).Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}
}
