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

	"github.com/go-kratos/kratos/contrib/registry/etcd/v2"
	"github.com/go-kratos/kratos/v2"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	v1 "go-spring.org/go-kratos-http/idl/helloworld/v1"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
	clientv3 "go.etcd.io/etcd/client/v3"
)

func init() {
	// starter-spring.kratos.http registers one server bean per ${spring.kratos-http.<name>} entry and no
	// service: this package provides the Driver that assembles the "api"
	// instance and owns the etcd registrar through native kratos.Option values.
	gs.Provide(newProviderDriver,
		gs.IndexArg(0, gs.TagArg("${kratos.provider.registry.etcd:=127.0.0.1:2379}")),
	).Name("providerDriver").Caller(1)
}

// newProviderDriver builds the Driver with the etcd registrar the provider
// publishes into, so the consumer can discover it; an empty address means no
// registration.
func newProviderDriver(registryAddr string) (StarterKratosHTTP.Driver, error) {
	var opts []kratos.Option
	if registryAddr != "" {
		cli, err := clientv3.New(clientv3.Config{Endpoints: []string{registryAddr}})
		if err != nil {
			return nil, err
		}
		opts = append(opts, kratos.Registrar(etcd.New(cli)))
	}
	return providerDriver{opts: opts}, nil
}

// providerDriver builds the transport server from the entry's config, adds
// the registrar options and serves it through a kratos.App.
type providerDriver struct {
	opts []kratos.Option
}

func (d providerDriver) CreateServer(_ context.Context, _ string, c StarterKratosHTTP.Config) (*StarterKratosHTTP.Server, error) {
	srv := khttp.NewServer(c.ServerOptions()...)
	if err := register(srv); err != nil {
		return nil, err
	}
	return StarterKratosHTTP.NewServer(c, srv, kratos.New(append([]kratos.Option{kratos.Name(c.Name), kratos.Server(srv)}, d.opts...)...)), nil
}

// register binds GreeterService onto the kratos http transport server; the
// server never learns about v1.GreeterHTTPServer.
func register(s *khttp.Server) error {
	v1.RegisterGreeterHTTPServer(s, &GreeterService{})
	return nil
}

// GreeterService implements the GreeterServer interface generated from
// helloworld.proto. The greeting is folded directly into the handler rather
// than the kratos scaffold's internal/{biz,service,data} layering, matching the
// flat provider/handler.go shape the other contrib examples use.
type GreeterService struct {
	v1.UnimplementedGreeterServer
}

// SayHello echoes the request name back as "Hello <name>", giving the consumer
// a deterministic value to assert on over http.
func (s *GreeterService) SayHello(ctx context.Context, in *v1.HelloRequest) (*v1.HelloReply, error) {
	// Business log line, emitted through go-spring's log module.
	log.Info(ctx, log.TagBizDef, "SayHello", log.String("name", in.Name))
	return &v1.HelloReply{Message: "Hello " + in.Name}, nil
}
