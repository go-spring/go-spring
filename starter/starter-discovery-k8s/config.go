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

// Package StarterDiscoveryK8s integrates Kubernetes-native service discovery
// into Go-Spring's client-side discovery abstraction (cloud/discovery).
//
// Inside a cluster the platform already registers every Pod behind a Service,
// so an application should discover peers through that platform capability
// rather than stand up a second external discovery center (Nacos/Consul). This starter
// registers one or more discovery.Discovery backends — selected by name from a
// client starter's `discovery:` field — that resolve a Kubernetes Service name
// to the set of live Pod endpoints.
//
// Two modes are offered (see README):
//
//   - dns: resolves a headless Service's DNS SRV/A records. Zero extra
//     dependency, no RBAC, but DNS caching slows change propagation and there
//     is no per-endpoint metadata.
//   - endpointslice: watches the target Service's EndpointSlices through a
//     client-go informer. Real-time and carries Pod metadata (zone, ready
//     state), at the cost of a client-go dependency and get/list/watch RBAC on
//     endpointslices.
package StarterDiscoveryK8s

import (
	"time"

	"go-spring.org/cloud/discovery"
	"go-spring.org/spring/gs"
	StarterK8s "go-spring.org/starter-k8s"
	"go-spring.org/stdlib/errutil"
)

// Mode names for Config.Mode.
const (
	ModeDNS           = "dns"
	ModeEndpointSlice = "endpointslice"
)

// Config binds one Kubernetes discovery backend under
// "${spring.discovery.<name>}" with backend=k8s. The instance name becomes
// the bean name that a client starter references via its `discovery:` field
// (e.g. redis `discovery: main`). The service name passed to Resolve/Watch
// is the Kubernetes Service name; this Config supplies the surrounding context
// (namespace, port selection, auth) that turns it into live endpoints.
//
// This backend contributes a discovery.Discovery only — no registry. The
// family-wide registration keys (${spring.registration.service-name} / .addr)
// belong to the discovery core and are deliberately not bound here: in a cluster
// the platform already registers every Pod behind a Service.
type Config struct {
	// Enabled turns this entry off without deleting it. Default true;
	// a disabled entry contributes no beans (no resolver, no discovery).
	Enabled bool `value:"${enabled:=true}"`

	// Mode selects the discovery mechanism: "dns" (default, headless Service
	// DNS, zero dependency) or "endpointslice" (client-go informer, real-time).
	Mode string `value:"${mode:=dns}" expr:"$ in ['dns', 'endpointslice']"`

	// Namespace is the Kubernetes namespace the target Service lives in.
	Namespace string `value:"${namespace:=default}"`

	// PortName selects which named Service port to connect to.
	//   - dns mode: when set, an SRV query on "_<port-name>._tcp.<svc>..."
	//     yields both address and port; when empty an A query is used and the
	//     Port field supplies the port.
	//   - endpointslice mode: matches EndpointSlice port entries by name; when
	//     empty the Port field (or the slice's sole port) is used.
	PortName string `value:"${port-name:=}"`

	// Port is the numeric port used when PortName is empty. Required for dns
	// A-record mode (records carry no port); optional in endpointslice mode.
	Port int `value:"${port:=0}"`

	// ClusterDomain is the cluster DNS suffix used to build the Service FQDN in
	// dns mode. It has no effect in endpointslice mode.
	ClusterDomain string `value:"${cluster-domain:=cluster.local}"`

	// RefreshInterval is how often the dns-mode watcher re-resolves the Service
	// to detect endpoint changes (DNS has no push channel). Ignored in
	// endpointslice mode, which is driven by informer events.
	RefreshInterval time.Duration `value:"${refresh-interval:=10s}"`

	// Settings carries `kubeconfig` (path to a kubeconfig file; empty uses the
	// in-cluster ServiceAccount config), bound flat. Ignored in dns mode.
	StarterK8s.Settings

	// ResyncPeriod is the informer resync period in endpointslice mode. Zero
	// disables periodic resync (event-driven only). Ignored in dns mode.
	ResyncPeriod time.Duration `value:"${resync-period:=0}"`
}

// validate rejects a Config whose required fields for the chosen mode are
// missing, so a misconfiguration fails at startup rather than on first resolve.
func (c Config) validate() error {
	switch c.Mode {
	case ModeDNS:
		if c.PortName == "" && c.Port <= 0 {
			return errutil.Explain(nil, "discovery-k8s: dns mode requires port-name (SRV) or port (A record)")
		}
	case ModeEndpointSlice:
		// No hard requirement: PortName/Port narrow port selection, and empty
		// Kubeconfig means in-cluster. Port selection falls back to the slice's
		// sole port at resolve time.
	default:
		return errutil.Explain(nil, "discovery-k8s: invalid mode %q (want %q or %q)", c.Mode, ModeDNS, ModeEndpointSlice)
	}
	return nil
}

// newBackend builds the mode implementation for the given Config, the entry's
// observer, and the function that releases its background resources. The
// observer is handed back separately: its callbacks are dropped from the
// bean's PreStop, before any server stops, not with the background resources.
func newBackend(ctx *gs.ContextProvider, c Config, name string, discFactory discovery.ObserverFactory) (discovery.Discovery, discovery.Observer, func() error, error) {
	if err := c.validate(); err != nil {
		return nil, nil, nil, err
	}
	if discFactory == nil {
		return nil, nil, nil, errutil.Explain(nil, "discovery: observer factory is required")
	}
	obs, err := discFactory.New(obsSystem, name)
	if err != nil {
		return nil, nil, nil, err
	}
	switch c.Mode {
	case ModeDNS:
		d := newDNSDiscovery(c, nil, obs)
		return d, obs, d.Close, nil
	case ModeEndpointSlice:
		d, err := newEndpointSliceDiscovery(ctx.Context, c, obs)
		if err != nil {
			return nil, nil, nil, err
		}
		return d, obs, d.Close, nil
	default:
		// Unreachable: validate already rejected unknown modes.
		return nil, nil, nil, errutil.Explain(nil, "discovery-k8s: invalid mode %q", c.Mode)
	}
}
