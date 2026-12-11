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
	"context"
	"sync/atomic"

	"trpc.group/trpc-go/trpc-go/client"
	"trpc.group/trpc-go/trpc-go/server"
)

// streamStats counts the messages that crossed the streams, as seen by the
// stream filters on each side.
var streamStats struct {
	serverRecv, serverSent atomic.Int64
	clientRecv, clientSent atomic.Int64
}

// Stream filters differ from unary filters: a stream is created once and then
// carries many messages, so the filter wraps the stream and overrides the
// RecvMsg/SendMsg it wants to observe. Both are registered by name in init,
// since the server looks them up by name when it is built, and are switched
// on from trpc_go.yaml with stream_filter.
func init() {
	server.RegisterStreamFilter("streamstats", func(s server.Stream, _ *server.StreamServerInfo, handler server.StreamHandler) error {
		return handler(&countedServerStream{Stream: s})
	})
	client.RegisterStreamFilter("streamstats", func(ctx context.Context, desc *client.ClientStreamDesc, streamer client.Streamer) (client.ClientStream, error) {
		s, err := streamer(ctx, desc)
		if err != nil {
			return nil, err
		}
		return &countedClientStream{ClientStream: s}, nil
	})
}

// countedServerStream is the server side: RecvMsg is a message from the
// client, SendMsg one to it.
type countedServerStream struct {
	server.Stream
}

// RecvMsg counts messages, not calls: the read that reports io.EOF carries
// none.
func (s *countedServerStream) RecvMsg(m any) error {
	err := s.Stream.RecvMsg(m)
	if err == nil {
		streamStats.serverRecv.Add(1)
	}
	return err
}

func (s *countedServerStream) SendMsg(m any) error {
	streamStats.serverSent.Add(1)
	return s.Stream.SendMsg(m)
}

// countedClientStream is the client side of the same count.
type countedClientStream struct {
	client.ClientStream
}

// RecvMsg counts messages, not calls: the read that reports io.EOF carries
// none.
func (s *countedClientStream) RecvMsg(m any) error {
	err := s.ClientStream.RecvMsg(m)
	if err == nil {
		streamStats.clientRecv.Add(1)
	}
	return err
}

func (s *countedClientStream) SendMsg(m any) error {
	streamStats.clientSent.Add(1)
	return s.ClientStream.SendMsg(m)
}
