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
	"context"

	"dubbo.apache.org/dubbo-go/v3/server"
	StarterDubbo "go-spring.org/starter-dubbo"
	greet "go-spring.org/starter-dubbo/examples/basic/idl/proto"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// *Assembly bean builds (the process-level instance, this entry's protocol and
// the file's provider defaults), then this example's service registered on the
// native server. It is a bean, so the GreetingWord the provider reads is
// injected. The instance name is opaque to a driver — it may label with it,
// never branch on it — and here it is the group, so a reply names its server.
type apiDriver struct {
	asm *StarterDubbo.Assembly
	w   *GreetingWord
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterDubbo.ServerConfig) (*StarterDubbo.Server, error) {
	s, err := d.asm.NewServer(name, c)
	if err != nil {
		return nil, err
	}
	// dubbo-go keys an exported service by interface+group+version in one
	// process, so the group names the serving entry.
	if err := greet.RegisterGreetServiceHandler(s.Native(),
		&GreetProvider{word: d.w.Word, instance: name}, server.WithGroup(name)); err != nil {
		return nil, err
	}
	return s, nil
}
