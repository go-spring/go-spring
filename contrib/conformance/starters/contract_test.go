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

// families is every server starter the suite binds through: one entry key per
// family, the one that activates the module, and the name the application's
// Server bean must carry for it. go-zero and kitex are also driven in their
// own files because they serve a real request.
var families = []struct {
	name string
	key  string
	bean string
}{
	{"go-zero/rest", "spring.go-zero-rest.addr", "go-zero-rest"},
	{"go-zero/zrpc", "spring.go-zero-zrpc.addr", "go-zero-zrpc"},
	{"kitex", "spring.kitex.addr", "kitex"},
	{"kratos/grpc", "spring.kratos-grpc.api.addr", "api"},
	{"kratos/http", "spring.kratos-http.api.addr", "api"},
	{"kratos/ws", "spring.kratos-ws.api.addr", "api"},
	{"goframe/grpc", "spring.goframe-grpc.api.addr", "api"},
	{"goframe/http", "spring.goframe-http.api.addr", "api"},
	{"goframe/tcp", "spring.goframe-tcp.api.addr", "api"},
	{"goframe/ws", "spring.goframe-ws.api.addr", "api"},
}

// TestConfiguredEntryNeedsItsServerBean is the contract every server starter
// shares: a configured entry is built through the Server bean named after it,
// and an application that contributes none fails validation naming the bean.
func TestConfiguredEntryNeedsItsServerBean(t *testing.T) {
	for _, f := range families {
		t.Run(f.name, func(t *testing.T) {
			err := gs.Configure(func(app gs.App) {
				app.Property(f.key, "127.0.0.1:0")
			}).Validate()
			if err == nil {
				t.Fatalf("Validate() = nil, want an error naming the missing Server bean %q", f.bean)
			}
			if !strings.Contains(err.Error(), f.bean) {
				t.Fatalf("Validate() = %v, want it to name the missing Server bean %q", err, f.bean)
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
