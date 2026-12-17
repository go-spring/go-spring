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

	"github.com/go-kratos/kratos/v2"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
)

// Two Driver beans, one per instance: each builds the server through NewServer
// with the native kratos.Option a registrar is (the former OptionsFunc), then
// mounts its own middleware and route. The instance name is opaque to a driver,
// so the tag difference is two beans, selected per entry.
type apiDriver struct{ rec *recorder }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosGRPC.Config) (*StarterKratosGRPC.Server, error) {
	s, err := StarterKratosGRPC.NewServer(name, c, kratos.Registrar(d.rec))
	if err != nil {
		return nil, err
	}
	s.GRPC().Use("/*", stamp("api"))
	s.GRPC().RegisterService(&tagServiceDesc, tagImpl{tag: "api"})
	return s, nil
}

type adminDriver struct{ rec *recorder }

func (d *adminDriver) CreateServer(ctx context.Context, name string, c StarterKratosGRPC.Config) (*StarterKratosGRPC.Server, error) {
	s, err := StarterKratosGRPC.NewServer(name, c, kratos.Registrar(d.rec))
	if err != nil {
		return nil, err
	}
	s.GRPC().Use("/*", stamp("admin"))
	s.GRPC().RegisterService(&tagServiceDesc, tagImpl{tag: "admin"})
	return s, nil
}
