// Package goframe-wssvr wires a goframe WebSocket server into the Go-Spring lifecycle. It
// provides the Driver bean that assembles the "api" instance and registers the
// composed controller on it; the framework starter owns the native server and
// drives startup and graceful shutdown.

package goframe_wssvr

import (
	"context"
	"go-spring.org/spring/gs"
	StarterGoFrameWS "go-spring.org/starter-goframe/ws"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Driver that assembles
	// the "api" instance. The Driver is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEWebsocketController) StarterGoFrameWS.Driver {
		return goframeWsDriver{ctrl: ctrl}
	}).Name("goframeWsDriver").Caller(1)
	gs.Provide(&GS_PROJECT_NAMEWebsocketController{})
}

// goframeWsDriver adds this service to the standard assembly.
type goframeWsDriver struct {
	StarterGoFrameWS.DefaultDriver
	ctrl *GS_PROJECT_NAMEWebsocketController
}

func (d goframeWsDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameWS.Config) (*StarterGoFrameWS.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// Routes go on the raw server because an upgrade route must not sit under
	// goframe's response-wrapping middleware.
	svr.WS().BindHandler("/ws/echo", d.ctrl.Echo)
	return svr, nil
}
