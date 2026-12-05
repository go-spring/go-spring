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

package StarterDiscoveryEtcd

import (
	"time"

	StarterEtcd "go-spring.org/starter-etcd"
)

// EtcdConfig binds the etcd cluster connection under ${spring.discovery.etcd}.
// The connection knobs and their `tls.*` block come from the shared
// [StarterEtcd.Settings], bound FLAT: the property keys are unchanged.
type EtcdConfig struct {
	// Enabled turns this named block off without deleting it. Default true;
	// a disabled block contributes no beans (no client, no registration,
	// no discovery, no health indicator).
	Enabled bool `value:"${enabled:=true}"`

	// Settings carries endpoints / username / password / dial-timeout / tls.*,
	// bound flat beside the capability's own keys.
	StarterEtcd.Settings

	// TTL is the lease duration attached to a registered instance. The registry
	// keeps the lease alive on a background keep-alive while the instance is up;
	// if the process dies the lease expires after roughly TTL and etcd removes
	// the key. etcd leases use whole-second TTLs, so sub-second values are
	// rounded up to one second.
	TTL time.Duration `value:"${ttl:=15s}" expr:"int($) > 0"`

	// KeyPrefix is prepended to every registered key so multiple applications can
	// share one cluster without collisions. Trailing slashes are preserved.
	KeyPrefix string `value:"${key-prefix:=/services/}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// probes the cluster once and fails startup if it is unreachable, surfacing
	// misconfiguration early. Default is false: a cluster that is not up yet
	// must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The 1500ms default
	// covers what ONE probe pays - dial, TLS handshake, auth and a trivial
	// request - so raise it only for a genuinely slow handshake; a server that
	// is not up yet is a reason to leave Ping off, not a longer wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this block (readiness/startup probes via starter-actuator). On by
	// default; set false to keep it out of the aggregated health report.
	Health bool `value:"${health:=true}"`
}

// ttlSeconds returns the lease TTL in whole seconds, clamped to a minimum of one
// second. etcd leases refuse TTLs below one second.
func (c EtcdConfig) ttlSeconds() int64 {
	d := c.TTL
	if d <= 0 {
		d = 15 * time.Second
	}
	s := int64(d / time.Second)
	if d%time.Second != 0 {
		s++
	}
	if s < 1 {
		s = 1
	}
	return s
}
