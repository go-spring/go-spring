// Package goframe-httpsvr wires a goframe HTTP server into the Go-Spring lifecycle. It
// provides the Driver bean that assembles the "api" instance and registers the
// composed controller on it; the framework starter owns the native server and
// drives startup and graceful shutdown.

package goframe_httpsvr

import (
	"context"
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"

	"GS_PROJECT_MODULE/idl/goframe-http/pb"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Driver that assembles
	// the "api" instance. The Driver is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGoFrameHTTP.Driver {
		return goframeHttpDriver{ctrl: ctrl}
	}).Name("goframeHttpDriver").Caller(1)
}

// goframeHttpDriver adds this service to the standard assembly.
type goframeHttpDriver struct {
	StarterGoFrameHTTP.DefaultDriver
	ctrl *GS_PROJECT_NAMEController
}

func (d goframeHttpDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// The response envelope is this service's own middleware.
	svr.HTTP().Group("/", func(group *ghttp.RouterGroup) {
		group.Middleware(ghttp.MiddlewareHandlerResponse)
		pb.RegisterGS_PROJECT_NAMEServer(group, d.ctrl)
	})
	return svr, nil
}
