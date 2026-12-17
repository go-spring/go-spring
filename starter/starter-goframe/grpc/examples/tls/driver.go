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

	StarterGoFrameGRPC "go-spring.org/starter-goframe/grpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// apiDriver is the application's Driver: the native transport credentials
// (TLS) handed to NewServer as a grpc.ServerOption, then this example's
// service registered on the native registrar.
type apiDriver struct{}

// tlsOptions loads the generated server pair and returns the native
// credentials option, appended after the ones Config derives.
func tlsOptions() ([]grpc.ServerOption, error) {
	cert, err := tls.LoadX509KeyPair("certs/server.crt", "certs/server.key")
	if err != nil {
		return nil, err
	}
	return []grpc.ServerOption{grpc.Creds(credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}))}, nil
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameGRPC.Config) (*StarterGoFrameGRPC.Server, error) {
	opts, err := tlsOptions()
	if err != nil {
		return nil, err
	}
	s, err := StarterGoFrameGRPC.NewServer(name, c, opts...)
	if err != nil {
		return nil, err
	}
	s.GRPC().RegisterService(&greeterServiceDesc, &greetingService{})
	return s, nil
}
