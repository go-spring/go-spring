// Package dubbosvr wires a Dubbo (triple) server into the Go-Spring lifecycle.
// It provides the Server bean that registers the composed controller on
// the server configured under spring.dubbo.server.<name> (see
// conf/app.properties); starter-dubbo owns the process-level dubbo-go instance
// and drives startup and graceful shutdown. Registries and other native
// capabilities come from the native dubbogo.yaml the global block points at.
package dubbosvr

import (
	"GS_PROJECT_MODULE/idl/dubbo/triple"
	"context"

	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"
)

func init() {
	// The starter registers no service: the Server bean named after the
	// entry (spring.dubbo.server.api) registers the composed controller. It
	// is a bean, so it injects this service's controller itself.
	gs.Provide(func(asm *StarterDubbo.Assembly, ctrl *GS_PROJECT_NAMEController) StarterDubbo.Server {
		return &apiServer{asm: asm, ctrl: ctrl}
	}).Name("api")
}

// apiServer is this service's Server bean: the standard assembly the injected
// *StarterDubbo.Assembly bean builds (the process-level instance, this
// entry's protocol and the file's provider defaults), then this service's
// handler registered on the native server. Native server.Options beyond those
// go through the same Assembly.NewServer call.
type apiServer struct {
	asm  *StarterDubbo.Assembly
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiServer) Build(ctx context.Context, name string, config StarterDubbo.ServerConfig, runtime *inbound.Runtime) (*StarterDubbo.Instance, error) {
	s, err := d.asm.NewServer(name, config)
	if err != nil {
		return nil, err
	}
	if err := triple.RegisterGS_PROJECT_NAMEServiceHandler(s.Native, d.ctrl); err != nil {
		return nil, err
	}
	return s, nil
}
