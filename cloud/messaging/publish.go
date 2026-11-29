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

import (
	"context"
	"slices"

	"go-spring.org/cloud/propagate"
	"go-spring.org/cloud/traffic"
)

// PublishFunc is one outbound send: the terminal every publish middleware wraps.
// It has the same shape as [Publisher.Publish], so a broker's wire encode (plus
// its trace injection) is the terminal and the shared concerns are middleware.
type PublishFunc func(ctx context.Context, topic string, msg *Message) error

// PublishMiddleware wraps a PublishFunc: the same func(next) next shape as the
// inbound chain, over the envelope rather than a broker message.
type PublishMiddleware func(PublishFunc) PublishFunc

// PublishChain composes publish middlewares into one, applied outermost-first:
// the envelope flows through mws[0], then mws[1], ... , then the terminal.
// PublishChain(f) with no middlewares returns f unchanged.
func PublishChain(f PublishFunc, mws ...PublishMiddleware) PublishFunc {
	for _, m := range slices.Backward(mws) {
		f = m(f)
	}
	return f
}

// EnsureID is the middleware that stamps a message id when the envelope carries
// none (see [EnsureMessageID]).
func EnsureID(next PublishFunc) PublishFunc {
	return func(ctx context.Context, topic string, msg *Message) error {
		EnsureMessageID(msg)
		return next(ctx, topic, msg)
	}
}

// LoadTest returns the middleware that, under synthetic load, injects the traffic
// marker into the envelope's headers; the broker's terminal carries them onto the
// wire. Traffic outside a load test is untouched.
func LoadTest(prop traffic.Propagator) PublishMiddleware {
	return func(next PublishFunc) PublishFunc {
		return func(ctx context.Context, topic string, msg *Message) error {
			if traffic.IsLoadTest(ctx, prop) {
				if msg.Headers == nil {
					msg.Headers = make(map[string]string)
				}
				prop.Inject(ctx, propagate.StringMap(msg.Headers))
			}
			return next(ctx, topic, msg)
		}
	}
}
