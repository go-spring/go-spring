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

	"dubbo.apache.org/dubbo-go/v3/common/extension"
	"dubbo.apache.org/dubbo-go/v3/filter"
	"dubbo.apache.org/dubbo-go/v3/server"
	StarterDubbo "go-spring.org/starter-dubbo"
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// native server (s.Native()). It is a bean, so a real application's driver
// would inject whatever its services need here.
type apiDriver struct {
	asm *StarterDubbo.Assembly
	g   *gate
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterDubbo.ServerConfig) (*StarterDubbo.Server, error) {
	s, err := d.asm.NewServer(name, c)
	if err != nil {
		return nil, err
	}
	n := s.Native()
	// dubbo-go'n own extension point: no starter wrapper. The closure
	// captures the injected bean, which is what a starter API would have
	// made awkward to express.
	extension.SetFilter(filterName, func() filter.Filter {
		return &gateFilter{gate: d.g}
	})
	// The filter is selected by provider.filter in the native file, not
	// by an option here.
	if err := n.Register(&EchoProvider{}, nil, server.WithInterface(echoInterface)); err != nil {
		return nil, err
	}
	return s, nil
}
