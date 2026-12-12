// Package trpcsvr wires a tRPC server into the Go-Spring lifecycle. It
// contributes the RegisterFunc of ${spring.trpc}, which starter-trpc calls
// with the server it built; starter-trpc owns server.Server and drives
// startup and graceful shutdown.
package trpcsvr

import (
	"go-spring.org/spring/gs"
	StarterTRPC "go-spring.org/starter-trpc"

	"GS_PROJECT_MODULE/idl/trpc/pb"
)

func init() {
	// The starter registers one server and no service: this package provides
	// the RegisterFunc, which is a bean so it can inject this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterTRPC.RegisterFunc {
		return func(s *StarterTRPC.Server) error {
			pb.RegisterGS_PROJECT_NAMEService(s, ctrl)
			return nil
		}
	}).Name("trpcServiceRegistration").Caller(1)
}
