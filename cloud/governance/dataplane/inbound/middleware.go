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

package inbound

import (
	"context"
	"slices"
)

// Handler is one delivery's terminal work. It is the shape [Inbound.Run] already
// takes, so a governance handle and a plain handler compose the same way.
type Handler func(ctx context.Context) error

// Middleware wraps a Handler: the same func(next) next shape as HTTP and
// messaging middleware, over the ctx-only delivery seam every broker shares.
type Middleware func(Handler) Handler

// Chain composes middlewares into one, applied outermost-first: a delivery flows
// through ms[0], then ms[1], ... , then the terminal handler. Chain(h) with no
// middlewares returns h unchanged.
func Chain(h Handler, mws ...Middleware) Handler {
	for _, m := range slices.Backward(mws) {
		h = m(h)
	}
	return h
}
