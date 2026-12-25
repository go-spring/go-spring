// Package trpcsvr wires a tRPC server into the Go-Spring lifecycle. It
// contributes the Server bean of ${spring.trpc}, which starter-trpc builds the
// server through once the trpc_go.yaml is loaded; starter-trpc owns
// server.Server and drives startup and graceful shutdown.
package trpcsvr

import (
	"GS_PROJECT_MODULE/idl/trpc/pb"
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"
)

func init() {
	// The starter registers the server only when a Server bean exists: this
	// package provides it, named after the family, and it injects this
	// service's controller itself. A process that only calls tRPC services
	// drops this package (see conf/app.properties).
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterTRPC.Server {
		return &apiServer{ctrl: ctrl}
	}).Name("api")
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds (the server the trpc_go.yaml describes), then
// this service's controller registered on it.
type apiServer struct {
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterTRPC.Config, runtime *inbound.Runtime) (*StarterTRPC.Instance, error) {
	s, err := StarterTRPC.NewInstance(config)
	if err != nil {
		return nil, err
	}
	pb.RegisterGS_PROJECT_NAMEService(s.Server, d.ctrl)
	return s, nil
}
