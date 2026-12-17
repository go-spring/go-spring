// Package kratos_httpsvr wires a kratos HTTP server into the Go-Spring
// lifecycle. It provides the Driver bean that registers the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package kratos_httpsvr

import (
	"context"
	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"

	"GS_PROJECT_MODULE/idl/kratos-http/pb"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Driver that
	// registers this service on the "api" instance. It is a bean, so it injects
	// this service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterKratosHTTP.Driver {
		return &apiDriver{ctrl: ctrl}
	}).Name("api")
}

// apiDriver is this service's Driver: the standard assembly the starter's
// bundled DefaultDriver builds, then this service registers on it.
type apiDriver struct {
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosHTTP.Config) (*StarterKratosHTTP.Server, error) {
	s, err := StarterKratosHTTP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	pb.RegisterGS_PROJECT_NAMEServer(s.HTTP(), d.ctrl)
	return s, nil
}
