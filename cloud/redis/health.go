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

package redis

import (
	"context"

	"go-spring.org/cloud/actuator/health"
)

// NewHealth builds a health indicator for a family client, named
// "redis:<name>". A starter registers one per configured instance and exports
// it as health.Indicator, so an application that also imports
// starter-actuator gets Redis readiness folded into /readiness with no extra
// wiring.
//
// The probe is the cheapest read-only round trip: a PING through the client's
// full chain, so it exercises exactly what traffic exercises — addressing,
// protection, the terminal — and not just a bare socket. PING is a quiet op
// (see [Client.operation]): its success line is levelled to Debug, so a
// periodic probe does not flood the log.
func NewHealth(name string, c *Client) *health.Indicator {
	return &health.Indicator{Name: "redis:" + name, Probe: func(ctx context.Context) error {
		_, err := c.NewCommand("PING").Result(ctx)
		return err
	}}
}
