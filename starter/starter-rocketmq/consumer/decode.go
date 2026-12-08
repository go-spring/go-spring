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

// decode.go holds the inbound side's RocketMQ decoding: the envelope mapping
// and the W3C trace context carried in the message user properties.

package StarterRocketMQConsumer

import (
	"context"
	"time"

	"github.com/apache/rocketmq-client-go/v2/primitive"
	"go-spring.org/cloud/messaging"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// fromMessageExt builds a messaging.Message from a received MessageExt.
func fromMessageExt(ext *primitive.MessageExt) *messaging.Message {
	return &messaging.Message{
		Key:       ext.GetProperty(primitive.PropertyKeys),
		Payload:   ext.Body,
		Headers:   ext.GetProperties(),
		Timestamp: time.UnixMilli(ext.StoreTimestamp),
	}
}

// extractTraceContext pulls the upstream trace context out of props. It returns
// the input ctx unchanged when nothing was propagated. It runs before the
// consume's operation is declared, so the executor's consumer span nests under
// the producer's rather than starting a new trace root.
func extractTraceContext(ctx context.Context, props map[string]string) context.Context {
	if len(props) == 0 {
		return ctx
	}
	return otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(props))
}
