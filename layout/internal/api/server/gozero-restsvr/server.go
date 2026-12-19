// Package gozero-restsvr wires a go-zero REST server into the Go-Spring lifecycle. It
// provides the Server bean that mounts the composed controller; the
// framework starter owns the native server and drives startup and graceful
// shutdown.

package gozero_restsvr

import (
	"GS_PROJECT_MODULE/idl/gozero-rest/handler"
	"context"
	"net/http"

	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"
)

func init() {
	// The starter registers no route: this package provides the Server bean
	// that mounts them. It is a bean, so it injects this service's controller.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGoZeroREST.Server {
		return &apiServer{ctrl: ctrl}
	}).Name("api")
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds (the native RestConf), then this service's routes on it. A rest.RunOption the
// service needs is handed to StarterGoZeroREST.NewServer here instead.
type apiServer struct {
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterGoZeroREST.Config, runtime *inbound.Runtime) (*StarterGoZeroREST.Instance, error) {
	s, err := StarterGoZeroREST.NewInstance(config, nil)
	if err != nil {
		return nil, err
	}
	routes(s.REST, d.ctrl)
	return s, nil
}

// routes owns the whole router: middleware first, then routes. The generated
// handler.RegisterHandlers targets a stdlib ServeMux with "METHOD /path"
// patterns, so the mux is the single handler and each route is registered on
// svr in go-zero's own method/path form; ServeMux re-matches the request and
// fills the path variables the handlers read with r.PathValue.
func routes(svr *rest.Server, logic handler.GS_PROJECT_NAMELogic) {
	mux := http.NewServeMux()
	handler.RegisterHandlers(mux, logic)
	for _, r := range []rest.Route{
		{Method: http.MethodGet, Path: "/ping"},
		{Method: http.MethodPost, Path: "/orders"},
		{Method: http.MethodPost, Path: "/orders/:id/pay"},
		{Method: http.MethodPost, Path: "/orders/:id/ship"},
		{Method: http.MethodPost, Path: "/users"},
		{Method: http.MethodPost, Path: "/users/:id/upgrade"},
	} {
		r.Handler = mux.ServeHTTP
		svr.AddRoute(r)
	}
}
