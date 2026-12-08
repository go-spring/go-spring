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

package StarterElasticsearch

import (
	"context"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/stdlib/errutil"
)

// HealthCheck reports whether the Elasticsearch cluster is reachable by issuing
// an Info request. It is a thin readiness probe suitable for wiring into a
// health endpoint, and the single place an Elasticsearch liveness check is
// defined. The probe goes straight to the raw client on purpose: a readiness
// check must reflect the backend, not the wrapper. A context is always passed to
// Info so the probe inherits cancellation and a deadline from its caller.
func HealthCheck(ctx context.Context, client *Client) error {
	res, err := client.Client.Info(client.Client.Info.WithContext(ctx))
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() {
		return errutil.Explain(nil, "elasticsearch: info returned %s", res.Status())
	}
	return nil
}

// NewClientHealth builds an indicator for an Elasticsearch client. It is
// registered once per configured instance and exported as health.Indicator, so
// an application that also imports starter-actuator gets Elasticsearch readiness
// folded into /readiness with no extra wiring.
//
// The probe delegates to [HealthCheck], the single liveness implementation:
// there is one place a readiness check is defined, so the indicator and an
// ad-hoc caller can never drift apart. A context is always passed so the probe
// inherits cancellation and a deadline from its caller.
func NewClientHealth(name string, c *Client) *health.Indicator {
	return &health.Indicator{Name: "elasticsearch:" + name, Probe: func(ctx context.Context) error {
		return HealthCheck(ctx, c)
	}}
}
