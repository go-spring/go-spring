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

import (
	"context"
)

// GlobalTransactional returns the @GlobalTransactional equivalent as a plain
// decorator: when method has steps registered in reg, it runs them as a [Saga]
// through coord instead of calling proceed; when it does not, it calls proceed
// transparently. This keeps the wiring a no-op for un-declared methods and does
// not parse or reflect over the business call.
//
// The saga id is taken from the context ([WithSagaID]); absent that, the method
// name is used as a last resort, which is only correct for a single in-flight
// instance and is why callers are expected to set an explicit id.
//
// There is deliberately no shared interceptor-chain protocol: the decorator is
// an ordinary function, and combining cross-cutting concerns is ordinary
// nesting —
//
//	func (s *OrderService) Place(ctx context.Context, req Req) error {
//	    if err := security.Require(ctx, "orders:write"); err != nil {
//	        return err
//	    }
//	    return transaction.GlobalTransactional(s.coord, s.reg)(ctx, "OrderService.Place", func(ctx context.Context) error {
//	        return s.place(ctx, req)
//	    })
//	}
func GlobalTransactional(coord Coordinator, reg *StepRegistry) func(ctx context.Context, method string, proceed func(context.Context) error) error {
	return func(ctx context.Context, method string, proceed func(context.Context) error) error {
		steps, ok := reg.Lookup(method)
		if !ok {
			return proceed(ctx)
		}
		id, ok := SagaIDFromContext(ctx)
		if !ok {
			id = method
		}
		_, err := coord.Execute(ctx, Saga{ID: id, Method: method, Steps: steps})
		return err
	}
}
