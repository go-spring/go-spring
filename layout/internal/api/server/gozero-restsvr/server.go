// Package gozero-restsvr wires a go-zero REST server into the Go-Spring lifecycle. It
// provides the RegisterFunc bean that mounts the composed controller; the
// framework starter owns the native server and drives startup and graceful
// shutdown.

package gozero_restsvr

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"

	"GS_PROJECT_MODULE/idl/gozero-rest/handler"
)

func init() {
	// The starter registers no route: this package provides the RegisterFunc
	// that mounts them. It is a bean, so it injects this service's controller.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterGoZeroREST.RegisterFunc {
		return func(_ string, s *rest.Server) error {
			routes(s, ctrl)
			return nil
		}
	}).Caller(1)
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
