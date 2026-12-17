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
	"crypto/tls"
	"fmt"
	"net"
	"path/filepath"

	"github.com/cloudwego/kitex/pkg/remote/trans/gonet"
	"github.com/cloudwego/kitex/server"
	StarterKitex "go-spring.org/starter-kitex"
	"go-spring.org/starter-kitex/examples/tls/kitex_gen/echo/echoservice"
)

// apiDriver is the application's Driver: the native server.Options Kitex is
// configured by and the services registered on the server, in one bean that
// injects what they need.
type apiDriver struct{}

// options is the native option list the server is built with, appended after
// the ones the starter derives from Config.
func (apiDriver) options(c StarterKitex.Config) ([]server.Option, error) {
	cert, err := tls.LoadX509KeyPair(filepath.Join(certDir, "server.crt"), filepath.Join(certDir, "server.key"))
	if err != nil {
		return nil, fmt.Errorf("load server certificate: %w", err)
	}
	ln, err := net.Listen("tcp", c.Addr)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", c.Addr, err)
	}
	return []server.Option{
		server.WithTransServerFactory(gonet.NewTransServerFactory()),
		server.WithTransHandlerFactory(gonet.NewSvrTransHandlerFactory()),
		server.WithListener(tls.NewListener(ln, &tls.Config{
			Certificates: []tls.Certificate{cert},
		})),
	}, nil
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterKitex.Config) (*StarterKitex.Server, error) {
	opts, err := apiDriver{}.options(c)
	if err != nil {
		return nil, err
	}
	srv, err := StarterKitex.NewServer(c, opts...)
	if err != nil {
		return nil, err
	}
	s := srv.Server()
	if err := echoservice.RegisterService(s, &EchoServiceImpl{}); err != nil {
		return nil, err
	}
	return srv, nil
}
