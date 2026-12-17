// Package trpcsvr wires a tRPC server into the Go-Spring lifecycle. It
// contributes the Driver of ${spring.trpc}, which starter-trpc builds the
// server through once the trpc_go.yaml is loaded; starter-trpc owns
// server.Server and drives startup and graceful shutdown.
package trpcsvr

import (
	"context"
	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"

	"GS_PROJECT_MODULE/idl/trpc/pb"
)

func init() {
	// The starter registers one server and no service: this package provides
	// the Driver, which is a bean so it can inject this service's controller
	// itself. Setting spring.trpc.driver=api is what makes the process a
	// server (see conf/app.properties).
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterTRPC.Driver {
		return &apiDriver{ctrl: ctrl}
	}).Name("api")
}

// apiDriver is this service's Driver: the standard assembly the starter's
// bundled DefaultDriver builds (the server the trpc_go.yaml describes), then
// this service's controller registered on it.
type apiDriver struct {
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterTRPC.Config) (*StarterTRPC.Server, error) {
	s, err := StarterTRPC.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	pb.RegisterGS_PROJECT_NAMEService(s, d.ctrl)
	return s, nil
}
