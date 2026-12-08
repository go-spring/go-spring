// Package gozero_restsvr wires go-zero handlers into a single controller and
// registers it. NewServer (see server.go) injects the controller by its own
// type and mounts the goctl-generated routes on the go-zero server.
package gozero_restsvr

import (
	"GS_PROJECT_MODULE/idl/gozero-rest/handler"
	types "GS_PROJECT_MODULE/idl/gozero-rest/types"
	orderCtrl "GS_PROJECT_MODULE/internal/api/controller/order"
	userCtrl "GS_PROJECT_MODULE/internal/api/controller/user"
	"context"

	"go-spring.org/spring/gs"
)

func init() {
	// Register the composed controller as a bean, exported as the
	// handler.GS_PROJECT_NAMELogic interface as well.
	gs.Provide(&GS_PROJECT_NAMEController{}).
		Export(gs.As[handler.GS_PROJECT_NAMELogic]())
}

// GS_PROJECT_NAMEController composes the go-zero order and user controllers
// into a single value that satisfies handler.GS_PROJECT_NAMELogic through
// embedding. Ping stays here at the protocol layer as a trivial health check.
type GS_PROJECT_NAMEController struct {
	orderCtrl.GozeroOrderController
	userCtrl.GozeroUserController
}

// Ping is kept at the protocol layer as a simple health-check endpoint.
func (c *GS_PROJECT_NAMEController) Ping(ctx context.Context, req *types.PingReq) (*types.PingResp, error) {
	return &types.PingResp{Message: "pong"}, nil
}
