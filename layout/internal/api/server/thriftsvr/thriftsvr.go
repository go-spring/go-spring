// Package thriftsvr wires a Thrift server into the Go-Spring lifecycle. It
// provides the Driver bean that builds the "api" instance under
// ${spring.thrift.api} (see conf/app.properties) on the starter's standard
// assembly and binds the generated processor; starter-thrift owns the native
// server and drives startup and graceful shutdown. Wrap the processor with
// middleware in the Driver as your service grows.
package thriftsvr

import (
	thrift "GS_PROJECT_MODULE/idl/thrift/gen"
	"context"

	"go-spring.org/spring/gs"
	StarterThrift "go-spring.org/starter-thrift"
)

func init() {
	// The starter registers one server bean per ${spring.thrift.<name>} entry
	// and binds no processor: this package provides the Driver that binds this
	// service's processor on the "api" instance. It is a bean, so it injects
	// this service's handler itself.
	gs.Provide(func(handler thrift.GS_PROJECT_NAMEService) StarterThrift.Driver {
		return &apiDriver{handler: handler}
	}).Name("api")
}

// apiDriver is this service's Driver: the standard assembly the starter's
// bundled DefaultDriver builds, then this service's processor bound on it.
type apiDriver struct {
	handler thrift.GS_PROJECT_NAMEService
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterThrift.Config) (*StarterThrift.Server, error) {
	s, err := StarterThrift.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	s.SetProcessor(thrift.NewGS_PROJECT_NAMEServiceProcessor(d.handler))
	return s, nil
}
