// Package goframe_grpcsvr wires goframe gRPC handlers into a single controller
// and registers it. NewServer (see server.go) injects the controller by its
// own type and registers it on the goframe gRPC server.
package goframe_grpcsvr

import (
	"GS_PROJECT_MODULE/idl/goframe-grpc/pb"
	orderCtrl "GS_PROJECT_MODULE/internal/api/controller/order"
	userCtrl "GS_PROJECT_MODULE/internal/api/controller/user"
	"context"

	"go-spring.org/spring/gs"
)

func init() {
	// Register the composed controller as a bean, exported as the generated
	// goframe gRPC server interface as well.
	gs.Provide(&GS_PROJECT_NAMEController{}).Export(gs.As[pb.GS_PROJECT_NAMEServer]())
}

// GS_PROJECT_NAMEController composes the per-domain goframe gRPC controllers
// into a single value that satisfies pb.GS_PROJECT_NAMEServer. The embedded
// controllers live in api/controller and adapt pb request/response types to
// application DTOs; the outer type only owns rpcs that are cross-domain (Ping).
type GS_PROJECT_NAMEController struct {
	orderCtrl.GoframeGrpcOrderController
	userCtrl.GoframeGrpcUserController
}

// Ping is the protocol-layer health check; it does not touch any application
// service and returns a fixed pong body.
func (c *GS_PROJECT_NAMEController) Ping(ctx context.Context, req *pb.PingReq) (*pb.PingResp, error) {
	return &pb.PingResp{Message: "pong"}, nil
}
