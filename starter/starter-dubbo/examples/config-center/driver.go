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
)

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// native server (s.Native()). It is a bean, so a real application's driver
// would inject whatever its services need here.
type apiDriver struct {
	asm *StarterDubbo.Assembly
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterDubbo.ServerConfig) (*StarterDubbo.Server, error) {
	s, err := d.asm.NewServer(name, c)
	if err != nil {
		return nil, err
	}
	n := s.Native()
	// No group here: it comes from the config center through the
	// provider.services entry that check.sh seeds into ZooKeeper.
	if err := n.Register(&EchoProvider{}, nil, server.WithInterface(echoInterface)); err != nil {
		return nil, err
	}
	return s, nil
}
