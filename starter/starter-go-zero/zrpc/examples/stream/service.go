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

package main

import (
	"io"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// The example declares its streaming service by hand, the same shape generated
// code uses, so it needs no protoc step. A stream lives in grpc.ServiceDesc's
// Streams field; the two flags say which directions carry messages. The
// well-known wrapperspb.Int32Value stands in for generated messages: the Count
// request carries N, each reply carries one number, and Sum answers with the
// total.
const (
	numbersServiceName = "example.v1.Numbers"
	countMethod        = "/" + numbersServiceName + "/Count"
	sumMethod          = "/" + numbersServiceName + "/Sum"
)

// numbersServer is the HandlerType of numbersServiceDesc.
type numbersServer interface {
	Count(req *wrapperspb.Int32Value, stream grpc.ServerStream) error
	Sum(stream grpc.ServerStream) error
}

// numbersService implements the two streaming methods.
type numbersService struct{}

// Count is server streaming: one request in, N replies out. Returning ends the
// stream, which the client sees as io.EOF.
func (s *numbersService) Count(req *wrapperspb.Int32Value, stream grpc.ServerStream) error {
	for i := int32(1); i <= req.GetValue(); i++ {
		if err := stream.SendMsg(wrapperspb.Int32(i)); err != nil {
			return err
		}
	}
	return nil
}

// Sum is client streaming: the server receives until the client closes its
// side — RecvMsg reports io.EOF — and then sends the single answer.
func (s *numbersService) Sum(stream grpc.ServerStream) error {
	var sum int32
	for {
		n := new(wrapperspb.Int32Value)
		switch err := stream.RecvMsg(n); err {
		case nil:
			sum += n.GetValue()
		case io.EOF:
			return stream.SendMsg(wrapperspb.Int32(sum))
		default:
			return err
		}
	}
}

var numbersServiceDesc = grpc.ServiceDesc{
	ServiceName: numbersServiceName,
	HandlerType: (*numbersServer)(nil),
	Methods:     []grpc.MethodDesc{},
	Streams: []grpc.StreamDesc{
		{StreamName: "Count", Handler: countHandler, ServerStreams: true},
		{StreamName: "Sum", Handler: sumHandler, ClientStreams: true},
	},
	Metadata: "numbers.proto",
}

// countHandler decodes the single request of a server-streaming call before
// handing the stream to the service.
func countHandler(srv any, stream grpc.ServerStream) error {
	req := new(wrapperspb.Int32Value)
	if err := stream.RecvMsg(req); err != nil {
		return err
	}
	return srv.(numbersServer).Count(req, stream)
}

// sumHandler hands the whole stream to the service, which reads it.
func sumHandler(srv any, stream grpc.ServerStream) error {
	return srv.(numbersServer).Sum(stream)
}
