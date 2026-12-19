// Package goframe_wssvr wires a goframe WebSocket server into the Go-Spring
// lifecycle. It provides the Server bean that binds the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package goframe_wssvr

import (
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterGoFrameWS "go-spring.org/starter-goframe/ws"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Server bean that
	// binds this service on the "api" entry. It is a bean, so it injects this
	// service's controller itself.
	gs.Provide(&GS_PROJECT_NAMEWebsocketController{})
	gs.Provide(func(ctrl *GS_PROJECT_NAMEWebsocketController) StarterGoFrameWS.Server {
		return &apiServer{ctrl: ctrl}
	}).Name("api")
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then this service binds on it.
type apiServer struct {
	ctrl *GS_PROJECT_NAMEWebsocketController
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterGoFrameWS.Config, runtime *inbound.Runtime) (*StarterGoFrameWS.Instance, error) {
	s, err := StarterGoFrameWS.NewInstance(config)
	if err != nil {
		return nil, err
	}
	// Routes go on the raw server because an upgrade route must not sit
	// under goframe's response-wrapping middleware.
	s.WS.BindHandler("/ws/echo", d.ctrl.Echo)
	return s, nil
}
