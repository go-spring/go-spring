// Package goframe_httpsvr wires a goframe HTTP server into the Go-Spring
// lifecycle. It provides the RegisterFunc bean that registers the composed
// controller on the "api" instance; the framework starter owns the native
// server and drives startup and graceful shutdown.

package goframe_httpsvr

import (
	"github.com/gogf/gf/v2/net/ghttp"
	"go-spring.org/spring/gs"
	StarterGoFrameHTTP "go-spring.org/starter-goframe/http"

	"GS_PROJECT_MODULE/idl/goframe-http/pb"
)

func init() {
	// The starter registers one server bean per instance under its family
	// prefix and no service: this package provides the RegisterFunc that mounts
	// this service on the "api" instance. It is a bean, so it injects this
	// service's controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGoFrameHTTP.RegisterFunc {
		return func(_ string, s *StarterGoFrameHTTP.Server) error {
			// The response envelope is this service's own middleware.
			s.HTTP().Group("/", func(group *ghttp.RouterGroup) {
				group.Middleware(ghttp.MiddlewareHandlerResponse)
				pb.RegisterGS_PROJECT_NAMEServer(group, ctrl)
			})
			return nil
		}
	}).Caller(1)
}
