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

	"trpc.group/trpc-go/trpc-go/codec"
	"trpc.group/trpc-go/trpc-go/filter"
)

func init() {
	// Register makes the filter nameable in trpc_go.yaml. There is no server
	// half here, so the server filter is nil.
	filter.Register("clientmeta", nil, addClientMeta)
}

// addClientMeta is a client-side unary filter: it runs around every call to a
// backend whose `filter` list names "clientmeta". It adds request metadata the
// server echoes back, so the self-test can prove the filter ran.
func addClientMeta(ctx context.Context, req, rsp any, next filter.ClientHandleFunc) error {
	msg := codec.Message(ctx)
	md := msg.ClientMetaData()
	if md == nil {
		md = codec.MetaData{}
	}
	md["x-client-filter"] = []byte("1")
	msg.WithClientMetaData(md)
	return next(ctx, req, rsp)
}
