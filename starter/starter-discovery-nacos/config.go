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

package StarterDiscoveryNacos

import StarterNacos "go-spring.org/starter-nacos"

// NacosConfig binds the Nacos naming-server connection under
// ${spring.discovery.nacos}. The connection knobs and their `tls.*` block come
// from the shared [StarterNacos.Settings], bound FLAT: the property keys are
// unchanged.
type NacosConfig struct {
	// Enabled turns this named block off without deleting it. Default true;
	// a disabled block contributes no beans (no client, no registration,
	// no discovery, no health indicator).
	Enabled bool `value:"${enabled:=true}"`

	// Settings carries the shared connection block (server list / namespace /
	// credentials / timeout / server options / SDK files / tls.*), bound flat
	// beside the capability's own keys.
	StarterNacos.Settings

	// Group is the service group the instance is published under. Discovery
	// clients must resolve within the same group.
	Group string `value:"${group:=DEFAULT_GROUP}"`

	// Cluster is the Nacos cluster name the instance belongs to.
	Cluster string `value:"${cluster:=DEFAULT}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// probes the cluster once and fails startup if it is unreachable, surfacing
	// misconfiguration early. Default is false: a cluster that is not up yet
	// must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
	//
	// The SDK takes no ctx, so the probe's budget is the SDK's own call
	// timeout (`timeout`); that is why there is no `ping-timeout` key here.
	Ping bool `value:"${ping:=false}"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this block (readiness/startup probes via starter-actuator). On by
	// default; set false to keep it out of the aggregated health report.
	Health bool `value:"${health:=true}"`
}
