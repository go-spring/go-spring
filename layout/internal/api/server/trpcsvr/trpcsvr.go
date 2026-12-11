// Package trpcsvr wires a tRPC server into the Go-Spring lifecycle. It
// provides the Driver bean that assembles the "api" instance under
// ${spring.trpc.api} (see conf/app.properties) and registers the composed
// controller on it as the generated service; starter-trpc owns the
// server.Server and drives startup and graceful shutdown.
package trpcsvr

import (
	"context"

	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"

	"GS_PROJECT_MODULE/idl/trpc/pb"
)

func init() {
	// The starter registers one server bean per ${spring.trpc.<name>} entry
	// and no service: this package provides the Driver that assembles the
	// "api" instance. The Driver is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterTRPC.Driver {
		return trpcDriver{ctrl: ctrl}
	}).Name("trpcDriver").Caller(1)
}

// trpcDriver adds this service to the standard assembly.
type trpcDriver struct {
	StarterTRPC.DefaultDriver
	ctrl *GS_PROJECT_NAMEController
}

func (d trpcDriver) CreateServer(ctx context.Context, name string, c StarterTRPC.Config) (*StarterTRPC.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	pb.RegisterGS_PROJECT_NAMEService(svr.TRPC(), d.ctrl)
	return svr, nil
}
