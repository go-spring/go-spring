// Package thriftsvr wires a Thrift server into the Go-Spring lifecycle. It
// provides the Server bean that builds the "api" instance under
// ${spring.thrift.api} (see conf/app.properties) on the starter's standard
// assembly and binds the generated processor; starter-thrift owns the native
// server and drives startup and graceful shutdown. Wrap the processor with
// middleware in the Server bean as your service grows.
package thriftsvr

import (
	thrift "GS_PROJECT_MODULE/idl/thrift/gen"
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterThriftServer "go-spring.org/starter-thrift/server"
)

func init() {
	// The starter registers one server bean per ${spring.thrift.<name>} entry
	// and binds no processor: this package provides the Server bean that binds
	// this service's processor on the "api" entry. It is a bean, so it injects
	// this service's handler itself.
	gs.Provide(func(handler thrift.GS_PROJECT_NAMEService) StarterThriftServer.Server {
		return &apiServer{handler: handler}
	}).Name("api")
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then this service's processor bound on it.
type apiServer struct {
	handler thrift.GS_PROJECT_NAMEService
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterThriftServer.Config, runtime *inbound.Runtime) (*StarterThriftServer.Instance, error) {
	s, err := StarterThriftServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	s.Processor = thrift.NewGS_PROJECT_NAMEServiceProcessor(d.handler)
	return s, nil
}
