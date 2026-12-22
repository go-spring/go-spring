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

package StarterLuaFilter

import (
	"context"

	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	starter.Component("lua-filter",
		starter.Kind("lua-filter"),
		starter.Claims("${spring.lua.filter}", ""),
		starter.Config[Config](),
	)

	// One filter per entry under "${spring.lua.filter}": spring.lua.filter.<name>
	// names one, and its key is the bean name, so callers select a filter with
	// gs.TagArg("guard") when wiring their *gs.HttpServeMux. The Destroy
	// callback closes the pooled Lua VMs at shutdown.
	//
	// `${spring.lua.filter:=}`: a baseline that sets a family key for every app
	// must not fail the apps that have no filter at all.
	gs.Module(gs.OnProperty("spring.lua.filter"), func(r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.lua.filter:=}", func(name string, c Config) error {
			r.Provide(newFilter, gs.IndexArg(1, gs.ValueArg(name)), gs.IndexArg(2, gs.ValueArg(c))).
				Name(name).
				Destroy(destroyFilter)
			return nil
		})
	})
	log.Debug(context.Background(), starterTag, "lua filter module registered", nil)
}

var (
	// starterTag identifies logs emitted by the lua filter starter.
	starterTag = log.RegisterAppTag("lua_filter", "")
)

// destroyFilter releases the VM pool held by a filter.
func destroyFilter(f *Filter) error {
	f.destroy()
	return nil
}
