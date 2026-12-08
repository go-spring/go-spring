// Package dubbosvr wires Dubbo (triple) controllers into a single composed
// controller and registers it. NewServer (see dubbosvr.go) injects the
// controller by its own type and registers it on the Dubbo server.
package dubbosvr

import (
	"GS_PROJECT_MODULE/idl/dubbo/triple"
	orderCtrl "GS_PROJECT_MODULE/internal/api/controller/order"
	userCtrl "GS_PROJECT_MODULE/internal/api/controller/user"
	"context"

	"go-spring.org/spring/gs"
)

func init() {
	// Register the composed controller as a bean, exported as the triple
	// service handler as well.
	gs.Provide(&GS_PROJECT_NAMEController{}).
		Export(gs.As[triple.GS_PROJECT_NAMEServiceHandler]())
}

// GS_PROJECT_NAMEController composes the Dubbo order and user controllers into
// a single controller that satisfies triple.GS_PROJECT_NAMEServiceHandler. The
// embedded controllers live in api/controller and adapt triple
// request/response types to application DTOs.
type GS_PROJECT_NAMEController struct {
	orderCtrl.DubboOrderController
	userCtrl.DubboUserController
}

// Ping is kept at the protocol layer as a simple health check endpoint.
func (c *GS_PROJECT_NAMEController) Ping(ctx context.Context, req *triple.PingReq) (*triple.PingResp, error) {
	return &triple.PingResp{Message: "pong"}, nil
}
