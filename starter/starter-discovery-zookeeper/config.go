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

package StarterDiscoveryZookeeper

import (
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
)

// ZookeeperConfig binds the ZooKeeper ensemble connection under
// ${spring.discovery}.
type ZookeeperConfig struct {
	// Enabled turns this entry off without deleting it. Default true;
	// a disabled entry contributes no beans (no session, no registration,
	// no discovery, no health indicator).
	Enabled bool `value:"${enabled:=true}"`

	// Servers lists the ZooKeeper ensemble members to connect to, e.g.
	// "127.0.0.1:2181". Required; setting it is what activates this starter
	// (fail-loud opt-in; no silent localhost).
	Servers []string `value:"${servers}" expr:"len($) > 0"`

	// SessionTimeout is the ZooKeeper session timeout. Ephemeral registration
	// nodes survive as long as the session; if the process dies ZooKeeper removes
	// them roughly one session timeout later. It also bounds the startup probe
	// (see Ping).
	SessionTimeout time.Duration `value:"${session-timeout:=10s}"`

	// BasePath is the parent znode under which service directories are created,
	// e.g. "/services". Persistent; created on demand.
	BasePath string `value:"${base-path:=/services}"`

	// Username / Password enable ZooKeeper digest authentication when set. Leave
	// both empty for an open ensemble.
	Username string `value:"${username:=}"`
	Password string `value:"${password:=}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// probes the cluster once and fails startup if it is unreachable, surfacing
	// misconfiguration early. Default is false: a cluster that is not up yet
	// must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
	//
	// The SDK call takes no ctx: it blocks until the session connects or the
	// session timeout elapses, so that timeout IS the budget; that is why there
	// is no `ping-timeout` key here.
	Ping bool `value:"${ping:=false}"`

	// Health controls whether the starter contributes a health.Indicator bean
	// for this entry (readiness/startup probes via starter-actuator). On by
	// default; set false to keep it out of the aggregated health report.
	Health bool `value:"${health:=true}"`

	// TLS configures the certificate surface of the session to the ensemble:
	// a CA bundle (tls.ca-file) for a privately signed server, a client pair
	// (tls.cert-file / tls.key-file) when the ensemble requires client
	// certificates, the expected peer name (tls.server-name) and an insecure
	// escape hatch. Off by default, so the entries keep ZooKeeper's plain TCP
	// transport.
	TLS security.TLSConfig `value:"${tls}"`
}

// Validate enforces the cross-field digest-auth rule: username and password
// are configured together, so a half-configured pair fails at bind time rather
// than on the first authenticated call.
func (c ZookeeperConfig) Validate() error {
	if (c.Username == "") != (c.Password == "") {
		return errutil.Explain(nil, "discovery-zookeeper: username and password must be set together")
	}
	return nil
}
