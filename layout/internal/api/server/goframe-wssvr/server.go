// Package goframe_wssvr wires a goframe WebSocket server into the Go-Spring
// lifecycle. It provides the Driver bean that binds the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package goframe_wssvr

import (
	"context"
	"go-spring.org/spring/gs"
	StarterGoFrameWS "go-spring.org/starter-goframe/ws"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Driver that binds
	// this service on the "api" instance. It is a bean, so it injects this
	// service's controller itself.
	gs.Provide(&GS_PROJECT_NAMEWebsocketController{})
	gs.Provide(func(ctrl *GS_PROJECT_NAMEWebsocketController) StarterGoFrameWS.Driver {
		return &apiDriver{ctrl: ctrl}
	}).Name("api")
}

// apiDriver is this service's Driver: the standard assembly the starter's
// bundled DefaultDriver builds, then this service binds on it.
type apiDriver struct {
	ctrl *GS_PROJECT_NAMEWebsocketController
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameWS.Config) (*StarterGoFrameWS.Server, error) {
	s, err := StarterGoFrameWS.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// Routes go on the raw server because an upgrade route must not sit
	// under goframe's response-wrapping middleware.
	s.WS().BindHandler("/ws/echo", d.ctrl.Echo)
	return s, nil
}
