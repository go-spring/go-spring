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
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

func init() {
	// starter-go-zero/rest registers one server bean per ${spring.go-zero-rest.<name>}
	// entry and no route: this package provides the Driver that assembles the
	// "api" instance. The Driver is a bean, so it injects the logic itself.
	gs.Provide(func(l *GreetLogic) StarterGoZeroREST.Driver { return providerDriver{l: l} }).Name("providerDriver").Caller(1)
}

// providerDriver adds the example's routes to the standard assembly.
type providerDriver struct {
	StarterGoZeroREST.DefaultDriver
	l *GreetLogic
}

func (d providerDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	RegisterHandlers(svr.REST(), &ServiceContext{Logic: d.l})
	return svr, nil
}
