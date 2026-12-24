/*
 * Copyright 2024 The Go-Spring Authors.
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

package gs_core

import (
	"context"
	"testing"

	"go-spring.org/log"
	"go-spring.org/spring/gs/internal/gs"
	"go-spring.org/spring/gs/internal/gs_bean"
	"go-spring.org/spring/gs/internal/gs_core/injecting"
	"go-spring.org/spring/gs/internal/gs_core/resolving"
	"go-spring.org/spring/gs/internal/gs_init"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

// Container is the core IoC container of the Go-Spring framework.
type Container struct {
	*resolving.Resolving
	*injecting.Injecting
	State gs.RefreshState
}

// New creates a new IoC container instance.
func New() *Container {
	return &Container{
		Resolving: resolving.New(),
		State:     gs.RefreshDefault,
	}
}

// Provide registers a new bean definition in the container. It panics once
// refresh or validation has started its resolving phase; the phase itself
// registers through its embedded Resolving so modules can still contribute
// beans before wiring begins.
func (c *Container) Provide(objOrCtor any, args ...gs.Arg) *gs_bean.BeanDefinition {
	if c.State >= gs.Refreshing {
		panic("container is already refreshing or refreshed")
	}
	return c.Resolving.Provide(objOrCtor, args...).Caller(2)
}

// Refresh performs the full container lifecycle startup.
// The container processes application beans in two phases:
//
//  1. Resolving phase:
//     Bean definitions are registered, configuration beans are scanned,
//     conditions are evaluated, and inactive beans are filtered out.
//
//  2. Injecting phase:
//     Dependencies are resolved and injected, and the final bean graph
//     is constructed starting from the specified root beans.
//
// After a successful refresh, resolving-phase metadata is discarded to
// reduce memory usage, and the container transitions to the Refreshed state.
//
// Parameters:
//   - p: configuration storage used for property resolution.
//   - roots: root bean definitions that act as entry points for dependency injection.
//
// Refresh should only be called once per container instance. If it fails,
// State stays claimed instead of rolling back, because the resolving phase may
// already have merged global beans and a retry would duplicate them. Close
// remains safe even when the injecting phase never started.
func (c *Container) Refresh(p flatten.Storage, roots []*gs_bean.BeanDefinition) error {
	if c.State != gs.RefreshDefault {
		return errutil.Explain(nil, "container already refreshed")
	}
	c.State = gs.RefreshPrepare
	log.Debug(context.Background(), log.TagAppDef, "container refresh started", func() []log.Field {
		return []log.Field{log.Int("root_beans", len(roots))}
	})

	// Step 1: Resolve and prepare all bean definitions.
	if err := c.Resolving.Refresh(p); err != nil {
		c.State = gs.Refreshing
		return errutil.Explain(err, "container resolving error")
	}
	c.State = gs.Refreshing

	// Step 2: Run the injecting phase and perform dependency wiring.
	c.Injecting = injecting.New(p)
	if err := c.Injecting.Refresh(roots, c.All()); err != nil {
		return err
	}

	// Step 3: Clear the initialization cache.
	// The gate keeps the global init cache alive under `go test`, where each
	// RunTest clones the bean registry but the process-wide init cache must
	// survive across runs (see gs_init.Beans).
	if !testing.Testing() {
		gs_init.Clear()
	}

	c.State = gs.Refreshed
	c.Resolving = nil
	log.Debug(context.Background(), log.TagAppDef, "container refresh complete", nil)
	return nil
}

// Validate runs the resolving and injecting checks without constructing any
// bean: conditions, duplicate beans, dependencies, constructor arguments and
// field/config bindings are all verified, but no constructor, Init callback or
// server runs. It is the graph-only counterpart of [Refresh].
func (c *Container) Validate(p flatten.Storage, roots []*gs_bean.BeanDefinition) error {
	if c.State != gs.RefreshDefault {
		return errutil.Explain(nil, "container already refreshed")
	}
	c.State = gs.RefreshPrepare

	if err := c.Resolving.Refresh(p); err != nil {
		c.State = gs.Refreshing
		return errutil.Explain(err, "container resolving error")
	}

	if err := injecting.New(p).Validate(roots, c.All()); err != nil {
		c.State = gs.Refreshing
		return err
	}

	c.State = gs.Refreshed
	c.Resolving = nil
	return nil
}

// Close invokes all registered destroyer callbacks. It is safe to call even
// when Refresh failed before the injecting phase started.
func (c *Container) Close() {
	if c.Injecting != nil {
		c.Injecting.Close()
	}
}

// PreStoppers returns the callbacks the app runs before any server stops —
// one per wired bean implementing gs.PreStopper. Nil when Refresh never
// reached the injecting phase.
func (c *Container) PreStoppers() []func(context.Context) {
	if c.Injecting == nil {
		return nil
	}
	return c.Injecting.PreStoppers()
}
