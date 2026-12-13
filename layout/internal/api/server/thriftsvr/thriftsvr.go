// Package thriftsvr wires a Thrift server into the Go-Spring lifecycle. It
// provides the RegisterFunc bean that binds the generated processor on the
// "api" instance under ${spring.thrift.api} (see conf/app.properties);
// starter-thrift owns the native server and drives startup and graceful
// shutdown. Wrap the processor with middleware in the RegisterFunc as your
// service grows.
package thriftsvr

import (
	thrift "GS_PROJECT_MODULE/idl/thrift/gen"

	"go-spring.org/spring/gs"
	StarterThrift "go-spring.org/starter-thrift"
)

func init() {
	// The starter registers one server bean per ${spring.thrift.<name>} entry
	// and binds no processor: this package provides the RegisterFunc that binds
	// this service's processor on the "api" instance. It is a bean, so it
	// injects this service's handler itself.
	gs.Provide(func(handler thrift.GS_PROJECT_NAMEService) StarterThrift.RegisterFunc {
		return func(_ string, s *StarterThrift.Server) error {
			s.SetProcessor(thrift.NewGS_PROJECT_NAMEServiceProcessor(handler))
			return nil
		}
	}).Caller(1)
}
