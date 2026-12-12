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
	dubbo "dubbo.apache.org/dubbo-go/v3"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes: one process-level dubbo
	// instance under spring.dubbo.global and one server per entry under
	// spring.dubbo.server. The claims mirror the two bindings exactly: gs-schema
	// checks each bound prefix against a declared claim.
	starter.Component("dubbo",
		starter.Kind("dubbo"),
		starter.Claims("${spring.dubbo.global}", ""),
		starter.Claims("${spring.dubbo.server}", ""),
		starter.Config[GlobalConfig](),
		starter.Config[ServerConfig](),
	)

	// One process-level instance, built once and shared by every server bean,
	// plus one gs.Server bean per "${spring.dubbo.server.<name>}" entry, named
	// "<family>.<name>" and exported so the application never wires the server
	// lifecycle itself. A server bean exists only when the application
	// contributes a [RegisterFunc]: without one there is nothing to serve.
	gs.Module(gs.OnProperty("spring.dubbo.server"), func(r gs.BeanProvider, p flatten.Storage) error {
		// Unnamed on purpose: the instance is injected by type, and naming it
		// "dubbo.instance" would collide with a server literally named instance.
		r.Provide(newInstance, gs.TagArg("${spring.dubbo.global}")).Caller(1)

		return conf.BindEach(p, "${spring.dubbo.server}", func(name string, c ServerConfig) error {
			// The instance (index 0) is autowired by type; the global block rides
			// in by value (index 3) so the server can read its protocol tuning.
			// The RegisterFunc (index 4) is selected by this entry's
			// ${register-func} key: unset → the single RegisterFunc bean (an error
			// when more than one is registered — then name the one to use); set →
			// that bean name, and naming a bean that does not exist fails loud.
			r.Provide(NewServer,
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				gs.IndexArg(3, gs.TagArg("${spring.dubbo.global}")),
				gs.IndexArg(4, gs.TagArg(c.RegisterFunc)),
			).Condition(gs.OnBean[RegisterFunc]()).Name("dubbo." + name).As[gs.Server]().Caller(1)
			return nil
		})
	})
}

// newInstance builds the process-level dubbo instance from the global block. A
// bad config file or option stops startup.
func newInstance(c GlobalConfig) (*dubbo.Instance, error) {
	opts, err := c.InstanceOptions()
	if err != nil {
		return nil, err
	}
	ins, err := dubbo.NewInstance(opts...)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: create instance")
	}
	return ins, nil
}
