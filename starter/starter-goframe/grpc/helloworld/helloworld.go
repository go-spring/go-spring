/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

// Package helloworld is the gRPC service the goframe gRPC examples serve: a Greeter
// whose request and reply are protobuf StringValue, so an example needs no
// protoc step. It is pure grpc-go — the ServiceDesc and the method handler
// have the shape generated code has, which is what lets the starter's gRPC server register
// them like any generated service — and an example contributes only its Greet.
package helloworld

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	ServiceName = "example.v1.Greeter"
	Method      = "/" + ServiceName + "/Greet"
)

// Server is the service an example implements.
type Server interface {
	Greet(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

var serviceDesc = grpc.ServiceDesc{
	ServiceName: ServiceName,
	HandlerType: (*Server)(nil),
	Methods:     []grpc.MethodDesc{{MethodName: "Greet", Handler: greetHandler}},
	Streams:     []grpc.StreamDesc{},
	Metadata:    "example.proto",
}

// Register registers srv on s, as protoc-gen-go-grpc's RegisterXxxServer does.
func Register(s grpc.ServiceRegistrar, srv Server) {
	s.RegisterService(&serviceDesc, srv)
}

func greetHandler(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
	req := new(wrapperspb.StringValue)
	if err := dec(req); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(Server).Greet(ctx, req)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: Method}
	handler := func(ctx context.Context, req any) (any, error) {
		return srv.(Server).Greet(ctx, req.(*wrapperspb.StringValue))
	}
	return interceptor(ctx, req, info, handler)
}

// Greet calls the service over conn with name, as a generated client's
// Greet does; the response headers come back in header when it is non-nil.
func Greet(ctx context.Context, conn grpc.ClientConnInterface, name string, header *metadata.MD, opts ...grpc.CallOption) (*wrapperspb.StringValue, error) {
	if header != nil {
		opts = append(opts, grpc.Header(header))
	}
	resp := new(wrapperspb.StringValue)
	err := conn.Invoke(ctx, Method, wrapperspb.String(name), resp, opts...)
	return resp, err
}
