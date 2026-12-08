// Package kratos_grpcsvr wires kratos-gRPC handlers into a single controller
// and registers it. NewServer (see server.go) injects the controller by its
// own type and registers it on the kratos gRPC transport server.
package kratos_grpcsvr

import (
	"GS_PROJECT_MODULE/idl/kratos-grpc/pb"
	orderCtrl "GS_PROJECT_MODULE/internal/api/controller/order"
	userCtrl "GS_PROJECT_MODULE/internal/api/controller/user"
	"context"

	"go-spring.org/spring/gs"
)

func init() {
	// Register the composed controller as a bean, exported as the generated
	// kratos-gRPC server interface as well.
	gs.Provide(&GS_PROJECT_NAMEController{}).Export(gs.As[pb.GS_PROJECT_NAMEServer]())
}

// GS_PROJECT_NAMEController composes the per-domain kratos-gRPC controllers
// into a single value that satisfies pb.GS_PROJECT_NAMEServer. The embedded
// controllers live in api/controller and adapt pb request/response types to
// application DTOs; the outer type only owns rpcs that are cross-domain (Ping).
type GS_PROJECT_NAMEController struct {
	orderCtrl.KratosGrpcOrderController
	userCtrl.KratosGrpcUserController
}

// Ping is the protocol-layer health check; it does not touch any application
// service and returns a fixed pong body.
func (c *GS_PROJECT_NAMEController) Ping(ctx context.Context, req *pb.PingReq) (*pb.PingResp, error) {
	return &pb.PingResp{Message: "pong"}, nil
}
