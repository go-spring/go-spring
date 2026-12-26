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

package StarterGormPostgreSQL

import (
	"context"

	"go-spring.org/cloud/governance/dataplane/outbound"
	gormcore "go-spring.org/starter-gorm"
)

// Driver defines how to create a PostgreSQL *gormcore.DB for one configured
// entry — THE extension point for customizing one instance. It is a CONTAINER
// BEAN: the starter registers the bundled [DefaultDriver] unconditionally, and
// an application may contribute its own Driver bean (exported via
// [go-spring.org/spring/gs.As]) — the entry's ${driver} key decides which one
// builds that instance. Because a custom driver is a bean, it may inject the
// configuration and beans it needs, including company config bound at wiring
// time.
//
// The driver owns the full assembly and returns the family's *gormcore.DB,
// already open and installed with the observe plugin and governance callbacks.
// The usual customization wraps [DefaultDriver.CreateClient] and then applies
// gorm-level changes to the returned DB (e.g. db.Use(plugin) or a callback). A
// driver that replaces assembly entirely owns its teardown on error.
//
// name is the config entry's key (spring.gorm.<name>) and is opaque to the
// driver: use it for logs and errors, never branch on it. Per-instance
// differences belong in [Config]; choosing another implementation belongs to
// the entry's ${driver} key.
type Driver interface {
	CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*gormcore.DB, error)
}

// DefaultDriver is the default implementation of the Driver interface.
type DefaultDriver struct{}

// CreateClient builds the dialect spec and opens the shared gorm client:
// assembly completes inside [gormcore.Open] (observe + governance applied).
func (DefaultDriver) CreateClient(ctx context.Context, name string, config Config, runtime *outbound.Runtime) (*gormcore.DB, error) {
	spec, err := build(ctx, config, runtime)
	if err != nil {
		return nil, err
	}
	return gormcore.Open(spec, runtime)
}
