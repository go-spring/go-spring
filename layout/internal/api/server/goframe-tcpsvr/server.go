// Package goframe_tcpsvr wires a goframe TCP server into the Go-Spring
// lifecycle. It provides the Driver bean that binds the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package goframe_tcpsvr

import (
	"context"
	"github.com/gogf/gf/v2/net/gtcp"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	StarterGoFrameTCP "go-spring.org/starter-goframe/tcp"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Driver that binds
	// this service on the "api" instance. It is a bean, so it injects this
	// service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMETCPController) StarterGoFrameTCP.Driver {
		return &apiDriver{ctrl: ctrl}
	}).Name("api")
}

// apiDriver is this service's Driver: the standard assembly the starter's
// bundled DefaultDriver builds, then this service binds on it.
type apiDriver struct {
	ctrl *GS_PROJECT_NAMETCPController
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameTCP.Config) (*StarterGoFrameTCP.Server, error) {
	s, err := StarterGoFrameTCP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// gtcp hands the handler a bare connection, outside any request
	// context, so the controller loop starts its own root context.
	s.TCP().SetHandler(func(conn *gtcp.Conn) {
		d.ctrl.Serve(log.RootFields(), conn.Conn)
	})
	return s, nil
}
