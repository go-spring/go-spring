// Package kratos_httpsvr wires a kratos HTTP server into the Go-Spring
// lifecycle. It provides the Server bean that registers the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package kratos_httpsvr

import (
	"GS_PROJECT_MODULE/idl/kratos-http/pb"
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Server bean that
	// registers this service on the "api" entry. It is a bean, so it injects
	// this service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterKratosHTTP.Server {
		return &apiServer{ctrl: ctrl}
	}).Name("api")
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then this service registers on it.
type apiServer struct {
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterKratosHTTP.Config, runtime *inbound.Runtime) (*StarterKratosHTTP.Instance, error) {
	s, err := StarterKratosHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	pb.RegisterGS_PROJECT_NAMEServer(s.HTTP, d.ctrl)
	return s, nil
}
