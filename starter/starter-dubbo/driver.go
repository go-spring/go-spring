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

package StarterDubbo

import (
	"context"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	// The imports package registers dubbo-go's protocol/registry plugins; the
	// library owns it so the configured protocol works without the application
	// knowing about it. The application's registry choice still needs the
	// matching plugin, which comes with the option its Driver passes.
	_ "dubbo.apache.org/dubbo-go/v3/imports"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to assemble one dubbo server instance — THE
// extension point, and the only place service registration and dubbo-go options
// live: the starter registers nothing. It is a CONTAINER BEAN: the starter
// registers the bundled [DefaultDriver] unconditionally, and an application may
// contribute its own Driver bean — the entry's ${driver} key decides which one
// an instance uses. Because a custom driver is a bean, it may inject the service
// implementations it needs at wiring time.
//
// Every instance under ${spring.dubbo} is built through a Driver. When several
// Driver beans coexist, each instance selects one by name via its ${driver} key
// (spring.dubbo.<name>.driver = <bean-name>); the key may stay empty only while
// the bundled [DefaultDriver] is the sole Driver bean — once the application
// contributes its own, leaving it empty is an ambiguity error that names the
// candidates — and naming a missing bean fails startup. name is the spring
// entry's name, so a driver can tell the entries apart.
//
// dubbo-go keeps its service definitions in process-global maps, and its
// internal health and reflection services are exported by every server with no
// per-instance key. As a result only ONE server can actually serve per process:
// a second entry fails at startup with "service already defined". The starter
// still creates one bean per entry; configure one served entry per process
// until dubbo-go changes this.
//
// The driver owns the FULL assembly and returns the [Server] complete — the
// server with its services registered. The bundled [DefaultDriver] is the
// standard assembly: a dubbo-go instance named by [Config.Name] with one
// protocol bound to Addr, and its server, with no registered service. Two
// customization shapes:
//
//   - ADD to the default: call [DefaultDriver.CreateServer] (or embed
//     DefaultDriver), then register services on [Server.Dubbo].
//
//   - REPLACE: call [Config.InstanceOptions], append the application's
//     registry, metrics, tracing and shutdown options, build the instance and
//     its server, and return it through [NewServer].
//
// It returns an error when the address or the port is invalid, at
// construction instead of at startup.
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard assembly with no registered service and no registry.
type DefaultDriver struct{}

// CreateServer builds the dubbo-go instance and its server from c.
func (DefaultDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	insOpts, err := c.InstanceOptions()
	if err != nil {
		return nil, err
	}
	ins, err := dubbo.NewInstance(insOpts...)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: create instance")
	}
	svr, err := ins.NewServer()
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: create server")
	}
	if c.Protocol == "" {
		c.Protocol = "tri"
	}
	log.Debug(ctx, log.TagAppDef, "create dubbo server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return NewServer(c, svr), nil
}
