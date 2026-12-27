// Package httpsvr bootstraps the HTTP server, registers routes and middleware chain.
package httpsvr

import (
	"GS_PROJECT_MODULE/idl/http/proto"
	"GS_PROJECT_MODULE/internal/api/server/httpsvr/middleware"
	"context"
	"net/http"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http/server"
)

func init() {
	// The stdlib net/http server is starter-http/server's ${spring.http.api};
	// this package provides the Server bean named after the entry, which
	// mounts the IDL routes on the mux.
	gs.Provide(newServer).Name("api")
}

// newServer builds the Server bean for the http entry.
func newServer(server *GS_PROJECT_NAMEController) *apiServer {
	return &apiServer{server: server}
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then every IDL route on the mux and the middleware
// chain around it.
type apiServer struct {
	server *GS_PROJECT_NAMEController
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Instance, error) {
	s, err := StarterHTTPServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	mux := s.ServeMux

	// Register all API endpoints defined in the proto to the router
	proto.InitRouter(mux, d.server)

	// Serve static files under "/static/" from "./public"
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("./public"))))

	// Apply the middleware chain to the mux; add your middleware.Middleware
	// values here.
	s.HTTPServer.Handler = middleware.Chain(mux)
	return s, nil
}
