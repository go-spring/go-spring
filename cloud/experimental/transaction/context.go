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

package transaction

import "context"

// idKey is the context key carrying a transaction id, partitioned by mode so a
// Saga id and a TCC id on the same request context do not overwrite each other.
type idKey struct {
	mode Mode
}

// WithID returns a context that carries id for mode, so the Global* decorator
// can pick up the instance's idempotency key from the request context instead of
// the business method inventing one. Set it at the edge (a middleware deriving
// it from a request/idempotency header).
func WithID(ctx context.Context, mode Mode, id string) context.Context {
	return context.WithValue(ctx, idKey{mode: mode}, id)
}

// IDFromContext returns the id previously stored by [WithID] for mode, and
// whether one was present.
func IDFromContext(ctx context.Context, mode Mode) (string, bool) {
	id, ok := ctx.Value(idKey{mode: mode}).(string)
	return id, ok
}

// WithSagaID returns a context that carries a Saga id; it is [WithID] with
// [ModeSaga].
func WithSagaID(ctx context.Context, id string) context.Context {
	return WithID(ctx, ModeSaga, id)
}

// SagaIDFromContext returns the Saga id previously stored by [WithSagaID], and
// whether one was present.
func SagaIDFromContext(ctx context.Context) (string, bool) {
	return IDFromContext(ctx, ModeSaga)
}
