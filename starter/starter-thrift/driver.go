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

package StarterThrift

import (
	"context"

	"go-spring.org/log"
)

// Driver interface defines how to assemble one Thrift server instance — THE
// extension point, and the only place the processor and any middleware around it
// live: the starter binds nothing. It is a CONTAINER BEAN: the starter registers
// the bundled [DefaultDriver] unconditionally, and an application may contribute
// its own Driver bean — the entry's ${driver} key decides which one an instance
// uses. Because a custom driver is a bean, it may inject the handler it needs at
// wiring time.
//
// Every instance under ${spring.thrift} is built through a Driver. When several
// Driver beans coexist, each instance selects one by name via its ${driver} key
// (spring.thrift.<name>.driver = <bean-name>); the key may stay empty only while
// the bundled [DefaultDriver] is the sole Driver bean — once the application
// contributes its own, leaving it empty is an ambiguity error that names the
// candidates — and naming a missing bean fails startup. name is the instance's
// own name, so one driver serving several instances can tell them apart.
//
// The driver owns the FULL assembly and returns the [Server] complete — the
// processor must be bound. The bundled [DefaultDriver] is the standard
// assembly: the configured address and wire settings, no processor. Two
// customization shapes:
//
//   - ADD to the default: call [DefaultDriver.CreateServer] (or embed
//     DefaultDriver), then bind the processor through [Server.SetProcessor].
//
//   - REPLACE: return [NewServer] with the processor you built.
//
// It returns an error when the configured protocol or transport is unknown,
// at construction instead of at startup.
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard assembly with no processor bound.
type DefaultDriver struct{}

// CreateServer validates the wire settings and returns the server the Driver
// binds a processor on.
func (DefaultDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	s := NewServer(c, nil)
	if _, err := s.protocolFactory(); err != nil {
		return nil, err
	}
	if _, err := s.transportFactory(); err != nil {
		return nil, err
	}
	log.Debug(ctx, log.TagAppDef, "create thrift server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return s, nil
}
