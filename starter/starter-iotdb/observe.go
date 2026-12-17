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

// observe.go is the operation declaration of this starter: the family
// vocabulary the resilience layer reads to emit spans, metrics and the access
// log. The starter only declares; the executor emits.

package StarterIoTDB

import (
	"context"
	"errors"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
)

// iotdbSystem is the bounded db.system value for this backend.
const iotdbSystem = "iotdb"

// accessTag is the static log tag for the IoTDB access log. It exists before
// the framework's first property refresh.
var accessTag = log.RegisterAppTag("iotdb", "access")

// operation builds the semantic identity of one IoTDB call. The operation word
// is "insert", "exec" or "query"; detail is the SQL statement, or empty for a
// tablet insert.
func operation(ctx context.Context, prop traffic.Propagator, service, kind, detail string) chain.Operation {
	op := chain.DBOp(ctx, prop, iotdbSystem, kind, detail)
	op.Observe.Log.Tag = accessTag
	op.Service = service
	return op
}

// isServerError reports whether err is a verdict from the server rather than a
// transport failure. Such an error is still returned to the caller, but it must
// not count as endpoint evidence for the breaker or endpoint suspension.
func isServerError(err error) bool {
	var execution *client.ExecutionError
	if errors.As(err, &execution) {
		return true
	}
	var batch *client.BatchError
	return errors.As(err, &batch)
}

// callOptions is the outcome declaration shared by every operation.
var callOptions = []chain.RunOption{
	chain.AnswerIf(isServerError),
}
