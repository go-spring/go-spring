// Package kratos_wssvr wires a kratos WebSocket server into the Go-Spring
// lifecycle. It provides the Driver bean that registers the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package kratos_wssvr

import (
	"context"
	"go-spring.org/spring/gs"
	StarterKratosWS "go-spring.org/starter-kratos/ws"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Driver that
	// registers this service on the "api" instance. It is a bean, so it injects
	// this service's controller itself.
	gs.Provide(&GS_PROJECT_NAMEWebsocketController{})
	gs.Provide(func(ctrl *GS_PROJECT_NAMEWebsocketController) StarterKratosWS.Driver {
		return &apiDriver{ctrl: ctrl}
	}).Name("api")
}

// apiDriver is this service's Driver: the standard assembly the starter's
// bundled DefaultDriver builds, then this service registers on it.
type apiDriver struct {
	ctrl *GS_PROJECT_NAMEWebsocketController
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterKratosWS.Config) (*StarterKratosWS.Server, error) {
	s, err := StarterKratosWS.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	if err := d.ctrl.Register(s.WS()); err != nil {
		return nil, err
	}
	return s, nil
}
