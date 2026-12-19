// Package goframe_httpsvr wires a goframe HTTP server into the Go-Spring
// lifecycle. It provides the Server bean that registers the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package goframe_httpsvr

import (
	"GS_PROJECT_MODULE/idl/goframe-http/pb"
	"context"

	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the Server bean that mounts
	// this service on the "api" entry. It is a bean, so it injects this
	// service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGoFrameHTTP.Server {
		return &apiServer{ctrl: ctrl}
	}).Name("api")
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then this service mounts on it.
type apiServer struct {
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterGoFrameHTTP.Config, runtime *inbound.Runtime) (*StarterGoFrameHTTP.Instance, error) {
	s, err := StarterGoFrameHTTP.NewInstance(config)
	if err != nil {
		return nil, err
	}
	// The response envelope is this service's own middleware.
	s.HTTP.Group("/", func(group *ghttp.RouterGroup) {
		group.Middleware(ghttp.MiddlewareHandlerResponse)
		pb.RegisterGS_PROJECT_NAMEServer(group, d.ctrl)
	})
	return s, nil
}
