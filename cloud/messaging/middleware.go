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

package messaging

import "slices"

// Middleware is the unit of the consume filter chain: it wraps a [Handler] and
// returns a handler that runs some concern (logging, idempotency, validation,
// custom metrics, ...) before delegating to the next one. It mirrors the HTTP
// middleware shape (func(http.Handler) http.Handler), with [Handler] in place
// of http.Handler.
type Middleware func(Handler) Handler

// Chain composes middlewares into one, applied outermost-first: a message flows
// through ms[0], then ms[1], ... , then the wrapped handler. This is the seam
// for ordering consume concerns. Chain() with no arguments is the identity.
func Chain(ms ...Middleware) Middleware {
	return func(next Handler) Handler {
		for _, m := range slices.Backward(ms) {
			next = m(next)
		}
		return next
	}
}

// Wrap returns h wrapped by mw; a nil mw is the identity. Every broker starter
// applies the application middleware through this one rule, so the ordering
// (middleware inside Recover) lives in a single place rather than in each ctor.
func Wrap(h Handler, mw Middleware) Handler {
	if mw == nil {
		return h
	}
	return mw(h)
}
