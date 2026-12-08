// Package gozero_restsvr wires a go-zero REST server into the Go-Spring
// lifecycle. It exports the gs.Server built by starter-go-zero/rest (a plain
// library that registers nothing) and mounts the goctl-generated routes on it.
// The generated types and handlers live under idl/gozero-rest; the starter
// owns the rest.Server (address under ${spring.go-zero.rest.server}, see
// conf/app.properties) and drives startup and graceful shutdown.
package gozero_restsvr

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/spring/gs"
	StarterGoZeroREST "go-spring.org/starter-go-zero/rest"

	"GS_PROJECT_MODULE/idl/gozero-rest/handler"
)

func init() {
	// The starter is a plain library: it registers nothing. This package
	// exports the gs.Server itself, gated on the address, and hands the
	// starter a register function that mounts this service's routes on the
	// server it creates.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.go-zero.rest.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.go-zero.rest.server.addr"))
}

// NewServer builds the go-zero REST server from ${spring.go-zero.rest.server}
// and mounts routes on it.
func NewServer(cfg StarterGoZeroREST.Config, ctrl *GS_PROJECT_NAMEController) (*StarterGoZeroREST.Server, error) {
	return StarterGoZeroREST.NewServer(cfg, func(svr *rest.Server) { routes(svr, ctrl) })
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
