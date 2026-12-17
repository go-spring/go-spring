// Package dubbosvr wires a Dubbo (triple) server into the Go-Spring lifecycle.
// It provides the Driver bean that registers the composed controller on
// the server configured under spring.dubbo.server.<name> (see
// conf/app.properties); starter-dubbo owns the process-level dubbo-go instance
// and drives startup and graceful shutdown. Registries and other native
// capabilities come from the native dubbogo.yaml the global block points at.
package dubbosvr

import (
	"context"
	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"

	"GS_PROJECT_MODULE/idl/dubbo/triple"
)

func init() {
	// The starter registers no service: the Driver (named "api", the entry's
	// spring.dubbo.server.api.driver) registers the composed controller. It
	// is a bean, so it injects this service's controller itself.
	gs.Provide(func(asm *StarterDubbo.Assembly, ctrl *GS_PROJECT_NAMEController) StarterDubbo.Driver {
		return &apiDriver{asm: asm, ctrl: ctrl}
	}).Name("api")
}

// apiDriver is this service's Driver: the standard assembly the injected
// *StarterDubbo.Assembly bean builds (the process-level instance, this
// entry's protocol and the file's provider defaults), then this service's
// handler registered on the native server. Native server.Options beyond those
// go through the same Assembly.NewServer call.
type apiDriver struct {
	asm  *StarterDubbo.Assembly
	ctrl *GS_PROJECT_NAMEController
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterDubbo.ServerConfig) (*StarterDubbo.Server, error) {
	s, err := d.asm.NewServer(name, c)
	if err != nil {
		return nil, err
	}
	if err := triple.RegisterGS_PROJECT_NAMEServiceHandler(s.Native(), d.ctrl); err != nil {
		return nil, err
	}
	return s, nil
}
