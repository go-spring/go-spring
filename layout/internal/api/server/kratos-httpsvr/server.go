// Package kratos-httpsvr wires a kratos HTTP server into the Go-Spring lifecycle. It
// provides the Driver bean that assembles the "api" instance and registers the
// composed controller on it; the framework starter owns the native server and
// drives startup and graceful shutdown.

package kratos_httpsvr

import (
	"context"
	"go-spring.org/spring/gs"
	StarterKratosHTTP "go-spring.org/starter-kratos/http"

	"GS_PROJECT_MODULE/idl/kratos-http/pb"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Driver that assembles
	// the "api" instance. The Driver is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterKratosHTTP.Driver {
		return kratosHttpDriver{ctrl: ctrl}
	}).Name("kratosHttpDriver").Caller(1)
}

// kratosHttpDriver adds this service to the standard assembly.
type kratosHttpDriver struct {
	StarterKratosHTTP.DefaultDriver
	ctrl *GS_PROJECT_NAMEController
}

func (d kratosHttpDriver) CreateServer(ctx context.Context, name string, c StarterKratosHTTP.Config) (*StarterKratosHTTP.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	pb.RegisterGS_PROJECT_NAMEServer(svr.HTTP(), d.ctrl)
	return svr, nil
}
