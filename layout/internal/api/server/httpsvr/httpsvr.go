// Package httpsvr bootstraps the HTTP server, registers routes and middleware chain.
package httpsvr

import (
	"GS_PROJECT_MODULE/idl/http/proto"
	"GS_PROJECT_MODULE/internal/api/server/httpsvr/middleware"
	"context"
	"net/http"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"
)

// ServerConfig carries the middleware sub-configs of this service's Server bean,
// bound from ${spring.httpsvr.*}.
type ServerConfig struct {
	RecoveryConfig middleware.RecoveryConfig `value:"${recovery}"`
	TraceConfig    middleware.TraceConfig    `value:"${trace}"`
	MetricConfig   middleware.MetricConfig   `value:"${metric}"`
}

func init() {
	// The stdlib net/http server is starter-http-server's ${spring.http.api};
	// this package provides the Server bean named after the entry, which
	// mounts the routes under the middleware chain. The middleware sub-configs
	// are bound onto the Server bean's constructor.
	gs.Provide(newServer, gs.TagArg("${spring.httpsvr:=}")).Name("api")
}

// newServer binds the middleware sub-configs once for the Server bean.
func newServer(config ServerConfig, server *GS_PROJECT_NAMEController) *apiServer {
	return &apiServer{config: config, server: server}
}

// apiServer is this service's Server bean: the standard assembly
// NewInstance builds, then every IDL route on the mux and the middleware
// chain around it.
type apiServer struct {
	config ServerConfig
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

	// Apply the middleware chain to the mux
	s.HTTPServer.Handler = (middleware.Chain(mux,
		middleware.Recovery(d.config.RecoveryConfig),
		middleware.Trace(d.config.TraceConfig),
		middleware.Metric(d.config.MetricConfig),
	))
	return s, nil
}
