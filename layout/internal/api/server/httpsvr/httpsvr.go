// Package httpsvr bootstraps the HTTP server, registers routes and middleware chain.
package httpsvr

import (
	"GS_PROJECT_MODULE/idl/http/proto"
	"GS_PROJECT_MODULE/internal/api/server/httpsvr/middleware"
	"net/http"

	"context"

	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"
)

// ServerConfig carries the middleware sub-configs of this service's Driver,
// bound from ${spring.httpsvr.*}.
type ServerConfig struct {
	RecoveryConfig middleware.RecoveryConfig `value:"${recovery}"`
	TraceConfig    middleware.TraceConfig    `value:"${trace}"`
	MetricConfig   middleware.MetricConfig   `value:"${metric}"`
}

func init() {
	// The stdlib net/http server is starter-http-server's ${spring.http.api};
	// this package provides the Driver bean the entry names
	// (spring.http.api.driver=api), which mounts the routes under the
	// middleware chain. The middleware sub-configs are bound onto the Driver's
	// constructor.
	gs.Provide(newDriver, gs.TagArg("${spring.httpsvr:=}")).Name("api").As[StarterHTTPServer.Driver]()
}

// newDriver binds the middleware sub-configs once for the Driver.
func newDriver(config ServerConfig, server *GS_PROJECT_NAMEController) *apiDriver {
	return &apiDriver{config: config, server: server}
}

// apiDriver is this service's Driver: the standard assembly the bundled
// DefaultDriver builds, then every IDL route on the mux and the middleware
// chain around it.
type apiDriver struct {
	config ServerConfig
	server *GS_PROJECT_NAMEController
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterHTTPServer.Config) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	mux := s.ServeMux()

	// Register all API endpoints defined in the proto to the router
	proto.InitRouter(mux, d.server)

	// Serve static files under "/static/" from "./public"
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("./public"))))

	// Apply the middleware chain to the mux
	s.SetHandler(middleware.Chain(mux,
		middleware.Recovery(d.config.RecoveryConfig),
		middleware.Trace(d.config.TraceConfig),
		middleware.Metric(d.config.MetricConfig),
	))
	return s, nil
}
