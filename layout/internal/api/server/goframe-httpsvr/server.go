// Package goframe_httpsvr wires a goframe HTTP server into the Go-Spring
// lifecycle. It provides the Driver bean that registers the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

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
	// prefix and no service: this package provides the Driver that mounts
	// this service on the "api" instance. It is a bean, so it injects this
	// service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGoFrameHTTP.Driver {
		return &apiDriver{ctrl: ctrl}
	}).Name("api")
}

// apiDriver is this service's Driver: the standard assembly the starter's
// bundled DefaultDriver builds, then this service mounts on it.
type apiDriver struct {
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoFrameHTTP.Config) (*StarterGoFrameHTTP.Server, error) {
	s, err := StarterGoFrameHTTP.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	// The response envelope is this service's own middleware.
	s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
		group.Middleware(ghttp.MiddlewareHandlerResponse)
		pb.RegisterGS_PROJECT_NAMEServer(group, d.ctrl)
	})
	return s, nil
}
