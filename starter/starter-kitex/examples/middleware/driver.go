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

	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/server"
	StarterKitex "go-spring.org/starter-kitex"
	"go-spring.org/starter-kitex/examples/middleware/kitex_gen/echo/echoservice"
)

// apiDriver is the application's Driver: the native server.Options Kitex is
// configured by (the former OptionsFunc) and the services registered on the
// server (the former RegisterFunc), in one bean that injects what they need.
type apiDriver struct {
	g *Greeter
}

// options is the native option list the server is built with, appended after
// the ones the starter derives from Config.
func (d *apiDriver) options(c StarterKitex.Config) ([]server.Option, error) {
	// The TTHeader handler is what carries a business error code on the
	// wire; Kitex does not install it by default.
	return []server.Option{
		server.WithMiddleware(countingServerMW),
		server.WithMetaHandler(transmeta.ServerTTHeaderHandler),
	}, nil
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	opts, err := d.options(c)
	if err != nil {
		return nil, err
	}
	srv, err := StarterKitex.NewServer(c, opts...)
	if err != nil {
		return nil, err
	}
	s := srv.Server()
	if err := echoservice.RegisterService(s, &EchoServiceImpl{greeter: d.g}); err != nil {
		return nil, err
	}
	return srv, nil
}
