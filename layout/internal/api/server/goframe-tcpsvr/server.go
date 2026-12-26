// Package goframe_tcpsvr wires a goframe TCP server into the Go-Spring
// lifecycle. It provides the Server bean that binds the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package goframe_tcpsvr

import (
	"context"

	"github.com/gogf/gf/v2/net/gtcp"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterGoFrameTCP "go-spring.org/starter-goframe/tcp"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Server bean that binds
	// this service on the "api" entry. It is a bean, so it injects this
	// service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMETCPController) StarterGoFrameTCP.Server {
		return &apiServer{ctrl: ctrl}
	}).Name("api")
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then this service binds on it.
type apiServer struct {
	ctrl *GS_PROJECT_NAMETCPController
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterGoFrameTCP.Config, runtime *inbound.Runtime) (*StarterGoFrameTCP.Instance, error) {
	s, err := StarterGoFrameTCP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	// gtcp hands the handler a bare connection, outside any request
	// context; the connection's lifetime belongs to this server instance, so
	// the controller loop derives from the Build ctx.
	s.TCP.SetHandler(func(conn *gtcp.Conn) {
		d.ctrl.Serve(ctx, conn.Conn)
	})
	return s, nil
}
