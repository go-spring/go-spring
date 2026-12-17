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
	greet "go-spring.org/starter-dubbo/examples/multi-server-named-driver/idl/proto"
)

// Two Driver beans, each owning one server's assembly on the shared
// process-level instance: the standard assembly the bundled DefaultDriver
// builds (protocol and provider defaults from the native file), then this
// server's services registered on the native server. What they register
// differs, and that difference is why they are two beans rather than one
// driver branching on the entry name.

type triDriver struct {
	asm *StarterDubbo.Assembly
}

func (d *triDriver) CreateServer(ctx context.Context, name string, c StarterDubbo.ServerConfig) (*StarterDubbo.Server, error) {
	s, err := d.asm.NewServer(name, c)
	if err != nil {
		return nil, err
	}
	if err := greet.RegisterGreetServiceHandler(s.Native(), &GreetProvider{}); err != nil {
		return nil, err
	}
	return s, nil
}

type dubboDriver struct {
	asm *StarterDubbo.Assembly
}

func (d *dubboDriver) CreateServer(ctx context.Context, name string, c StarterDubbo.ServerConfig) (*StarterDubbo.Server, error) {
	s, err := d.asm.NewServer(name, c)
	if err != nil {
		return nil, err
	}
	if err := s.Native().Register(&EchoProvider{}, nil, server.WithInterface(echoInterface)); err != nil {
		return nil, err
	}
	return s, nil
}
