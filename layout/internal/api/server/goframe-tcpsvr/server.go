// Package goframe-tcpsvr wires a goframe TCP server into the Go-Spring lifecycle. It
// provides the Driver bean that assembles the "api" instance and registers the
// composed controller on it; the framework starter owns the native server and
// drives startup and graceful shutdown.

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
	// prefix and no service: this package provides the Driver that assembles
	// the "api" instance. The Driver is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMETCPController) StarterGoFrameTCP.Driver {
		return goframeTcpDriver{ctrl: ctrl}
	}).Name("goframeTcpDriver").Caller(1)
}

// goframeTcpDriver adds this service to the standard assembly.
type goframeTcpDriver struct {
	StarterGoFrameTCP.DefaultDriver
	ctrl *GS_PROJECT_NAMETCPController
}

func (d goframeTcpDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameTCP.Config) (*StarterGoFrameTCP.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// gtcp hands the handler a bare connection, outside any request
	// context, so the controller loop starts its own root context.
	svr.TCP().SetHandler(func(conn *gtcp.Conn) {
		d.ctrl.Serve(log.RootFields(log.String("addr", c.Addr)), conn.Conn)
	})
	return svr, nil
}
