// Package kratos_wssvr wires a kratos WebSocket server into the Go-Spring
// lifecycle. It provides the Server bean that registers the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package kratos_wssvr

import (
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterKratosWS "go-spring.org/starter-kratos/ws"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Server bean that
	// registers this service on the "api" entry. It is a bean, so it injects
	// this service's controller itself.
	gs.Provide(&GS_PROJECT_NAMEWebsocketController{})
	gs.Provide(func(ctrl *GS_PROJECT_NAMEWebsocketController) StarterKratosWS.Server {
		return &apiServer{ctrl: ctrl}
	}).Name("api")
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then this service registers on it.
type apiServer struct {
	ctrl *GS_PROJECT_NAMEWebsocketController
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterKratosWS.Config, runtime *inbound.Runtime) (*StarterKratosWS.Instance, error) {
	s, err := StarterKratosWS.NewInstance(config)
	if err != nil {
		return nil, err
	}
	if err := d.ctrl.Register(s.WS); err != nil {
		return nil, err
	}
	return s, nil
}
