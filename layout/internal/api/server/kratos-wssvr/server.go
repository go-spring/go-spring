// Package kratos-wssvr wires a kratos WebSocket server into the Go-Spring lifecycle. It
// provides the Driver bean that assembles the "api" instance and registers the
// composed controller on it; the framework starter owns the native server and
// drives startup and graceful shutdown.

package kratos_wssvr

import (
	"context"
	"go-spring.org/spring/gs"
	StarterKratosWS "go-spring.org/starter-kratos/ws"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Driver that assembles
	// the "api" instance. The Driver is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEWebsocketController) StarterKratosWS.Driver {
		return kratosWsDriver{ctrl: ctrl}
	}).Name("kratosWsDriver").Caller(1)
	gs.Provide(&GS_PROJECT_NAMEWebsocketController{})
}

// kratosWsDriver adds this service to the standard assembly.
type kratosWsDriver struct {
	StarterKratosWS.DefaultDriver
	ctrl *GS_PROJECT_NAMEWebsocketController
}

func (d kratosWsDriver) CreateServer(ctx context.Context, name string, c StarterKratosWS.Config) (*StarterKratosWS.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	return svr, d.ctrl.Register(svr.WS())
}
