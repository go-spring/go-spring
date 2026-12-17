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
	"github.com/go-kratos/kratos/v2/registry"
	StarterKratosGRPC "go-spring.org/starter-kratos/grpc"
)

// apiDriver is the application's Driver: the server built through NewServer
// with the etcd registrar as a native kratos.Option, then this example's
// service registered on it.
type apiDriver struct {
	reg registry.Registrar
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosGRPC.Config) (*StarterKratosGRPC.Server, error) {
	s, err := StarterKratosGRPC.NewServer(name, c, kratos.Registrar(d.reg))
	if err != nil {
		return nil, err
	}
	s.GRPC().RegisterService(&greetDesc, greetImpl{})
	return s, nil
}
