// Package gozero-restsvr wires a go-zero REST server into the Go-Spring lifecycle. It
// provides the Driver bean that mounts the composed controller; the
// framework starter owns the native server and drives startup and graceful
// shutdown.

package gozero_restsvr

import (
	"context"
	"net/http"

	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"

	"GS_PROJECT_MODULE/idl/gozero-rest/handler"
)

func init() {
	// The starter registers no route: this package provides the Driver that
	// mounts them. It is a bean, so it injects this service's controller.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGoZeroREST.Driver {
		return &apiDriver{ctrl: ctrl}
	}).Name("api")
}

// apiDriver is this service's Driver: the standard assembly the starter's
// bundled DefaultDriver builds (the native RestConf with the shared
// ServiceConf applied), then this service's routes on it. A rest.RunOption the
// service needs is handed to StarterGoZeroREST.NewServer here instead.
type apiDriver struct {
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	s, err := StarterGoZeroREST.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	routes(s.REST(), d.ctrl)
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
