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

package helloworld

import (
	"context"
	"net"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"go-spring.org/stdlib/testing/assert"
)

type greeter struct{ prefix string }

func (g greeter) Greet(_ context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	if req.GetValue() == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	return wrapperspb.String(g.prefix + " " + req.GetValue()), nil
}

// serve starts a server on an in-memory listener with the given unary
// interceptor and returns a client connection to it.
func serve(t *testing.T, unary grpc.UnaryServerInterceptor) *grpc.ClientConn {
	t.Helper()
	ln := bufconn.Listen(1024 * 1024)
	var opts []grpc.ServerOption
	if unary != nil {
		opts = append(opts, grpc.ChainUnaryInterceptor(unary))
	}
	s := grpc.NewServer(opts...)
	Register(s, greeter{prefix: "Hi"})
	go func() { _ = s.Serve(ln) }()
	t.Cleanup(s.Stop)
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return ln.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	assert.That(t, err).Nil()
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestGreet(t *testing.T) {
	// Without an interceptor the handler calls the service directly.
	conn := serve(t, nil)
	resp, err := Greet(context.Background(), conn, "world", nil)
	assert.That(t, err).Nil()
	assert.That(t, resp.GetValue()).Equal("Hi world")
	_, err = Greet(context.Background(), conn, "", nil)
	assert.That(t, status.Code(err)).Equal(codes.InvalidArgument)
}

func TestGreetThroughInterceptor(t *testing.T) {
	var seen string
	conn := serve(t, func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		seen = info.FullMethod
		_ = grpc.SetHeader(ctx, metadata.Pairs("x-seen", info.FullMethod))
		return handler(ctx, req)
	})
	var md metadata.MD
	resp, err := Greet(context.Background(), conn, "world", &md)
	assert.That(t, err).Nil()
	assert.That(t, resp.GetValue()).Equal("Hi world")
	// The interceptor saw the full method name and its headers reach the caller.
	assert.That(t, seen).Equal(Method)
	assert.That(t, md.Get("x-seen")).Equal([]string{Method})
}
