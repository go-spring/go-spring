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

package StarterNeo4j

import "context"

// HealthCheck is the module's single connectivity probe: it verifies the server
// behind c is reachable. It goes straight to the raw driver on purpose — a
// readiness check must reflect the backend, not the rate limiter, and must not
// feed the operation metrics or the breaker's statistics — so it calls the
// raw driver's VerifyConnectivity directly rather than the governed Client method.
// The startup probe in [newClient] and the per-instance actuator indicator
// both delegate here, so there is exactly one implementation.
func HealthCheck(ctx context.Context, c *Client) error {
	return c.raw.VerifyConnectivity(ctx)
}
