// Package dubbosvr wires a Dubbo (triple) server into the Go-Spring lifecycle.
// It provides the Driver bean that assembles the "api" instance under
// ${spring.dubbo.api} (see conf/app.properties) and registers the composed
// controller on it as the generated service; starter-dubbo owns the dubbo-go
// instance and drives startup and graceful shutdown. A registry is a
// dubbo-go InstanceOption the driver appends (Config.InstanceOptions).
package dubbosvr

import (
	"context"

	"go-spring.org/spring/gs"
	StarterDubbo "go-spring.org/starter-dubbo"

	"GS_PROJECT_MODULE/idl/dubbo/triple"
)

func init() {
	// The starter registers one server bean per ${spring.dubbo.<name>} entry
	// and no service: this package provides the Driver that assembles the
	// "api" instance. The Driver is a bean, so it injects this service's
	// controller itself.
	gs.Provide(func(ctrl *GS_PROJECT_NAMEController) StarterDubbo.Driver {
		return dubboDriver{ctrl: ctrl}
	}).Name("dubboDriver").Caller(1)
}

// dubboDriver adds this service to the standard assembly.
type dubboDriver struct {
	StarterDubbo.DefaultDriver
	ctrl *GS_PROJECT_NAMEController
}

func (d dubboDriver) CreateServer(ctx context.Context, name string, c StarterDubbo.Config) (*StarterDubbo.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	return svr, triple.RegisterGS_PROJECT_NAMEServiceHandler(svr.Dubbo(), d.ctrl)
}
