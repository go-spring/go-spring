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

import (
	"context"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/controlplane/registration"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// nacosRegistry publishes instances to a Nacos naming service. Instances are
// registered as ephemeral: on the gRPC path the SDK holds a connection to the
// server instead of sending heartbeats, and Nacos drops the instance when that
// connection goes away. If the connection recovers the SDK re-registers the
// instance on its own, without calling back into this starter, so the
// self-healing path is invisible to the registration funnel and no heartbeat
// goroutine is needed here.
type nacosRegistry struct {
	client  namingClient
	group   string
	cluster string

	// obs is the block's observability layer; it carries the identity (system,
	// center) every reported attempt and log line is labelled with.
	obs registration.Observer
}

// newNacosRegistry returns a registry writing through client (the shared
// center client; any startup probe is the caller's opt-in ping, not part of
// StarterNacos.NewConfigClient) with c's group/cluster. It does NOT close client — the backend's bean destructor
// does.
func newNacosRegistry(c NacosConfig, client namingClient, obs registration.Observer) *nacosRegistry {
	return &nacosRegistry{client: client, group: c.Group, cluster: c.Cluster, obs: obs}
}

// Register publishes reg as an ephemeral Nacos instance. The SDK keeps it
// registered over its gRPC connection until Deregister. Registering the same
// ip:port again refreshes the entry.
func (r *nacosRegistry) Register(ctx context.Context, reg discovery.Instance) error {
	host, port, err := netutil.SplitHostPort(reg.Addr)
	if err != nil {
		return errutil.Explain(err, "discovery-nacos: register %q", reg.ServiceName)
	}
	// Nacos treats weight 0 as "receive no traffic", so an explicit 0 is the
	// drain signal and passes through untouched.
	weight := float64(reg.Weight)
	return registration.RegisterAttempt(ctx, r.obs, reg.ServiceName, registration.ReasonInitial, func(actx context.Context) error {
		ok, err := r.client.RegisterInstance(actx, vo.RegisterInstanceParam{
			Ip:          host,
			Port:        port,
			ServiceName: reg.ServiceName,
			GroupName:   r.group,
			ClusterName: r.cluster,
			Weight:      weight,
			Enable:      true,
			Healthy:     true,
			Ephemeral:   true,
			Metadata:    instanceMetadata(reg),
		})
		// A server-side rejection is a failed registration just as much as a
		// transport error, so both fold into the reported outcome.
		if err != nil {
			return errutil.Explain(err, "discovery-nacos: register %q", reg.ServiceName)
		}
		if !ok {
			return errutil.Explain(nil, "discovery-nacos: register %q was rejected by the server", reg.ServiceName)
		}
		return nil
	})
}

// Deregister removes the instance. It is idempotent: deregistering an instance
// that is not registered is a no-op on the Nacos side.
func (r *nacosRegistry) Deregister(ctx context.Context, reg discovery.Instance) error {
	host, port, err := netutil.SplitHostPort(reg.Addr)
	if err != nil {
		return errutil.Explain(err, "discovery-nacos: deregister %q", reg.ServiceName)
	}
	return registration.DeregisterAttempt(ctx, r.obs, reg.ServiceName, func(actx context.Context) error {
		ok, err := r.client.DeregisterInstance(actx, vo.DeregisterInstanceParam{
			Ip:          host,
			Port:        port,
			ServiceName: reg.ServiceName,
			GroupName:   r.group,
			Cluster:     r.cluster,
			Ephemeral:   true,
		})
		// Same rule as Register: a server-side rejection is a failed deregister just
		// as much as a transport error. Reporting it as success would flip the
		// published gauge to 0 while the instance is still in the registry — a leak
		// hidden behind a gauge saying the opposite.
		if err != nil {
			return errutil.Explain(err, "discovery-nacos: deregister %q", reg.ServiceName)
		}
		if !ok {
			return errutil.Explain(nil, "discovery-nacos: deregister %q was rejected by the server", reg.ServiceName)
		}
		return nil
	})
}

// UpdateWeight re-publishes reg with a new weight via the naming service's
// UpdateInstance. Because the instance stays ephemeral, the SDK's gRPC
// connection keeps it registered and discovery subscribers (the Nacos push
// channel) receive the new weight without any re-registration. Mirrors the etcd
// backend's UpdateWeight so both starters offer the same optional hot-reload
// API.
func (r *nacosRegistry) UpdateWeight(ctx context.Context, reg discovery.Instance, weight int) error {
	host, port, err := netutil.SplitHostPort(reg.Addr)
	if err != nil {
		return errutil.Explain(err, "discovery-nacos: update weight %q", reg.ServiceName)
	}
	// Weight 0 is the drain signal and passes through — Nacos natively treats
	// 0 as "receive no traffic".
	w := float64(weight)
	return registration.WeightChange(ctx, r.obs, reg.ServiceName, func(actx context.Context) error {
		ok, err := r.client.UpdateInstance(actx, vo.UpdateInstanceParam{
			Ip:          host,
			Port:        port,
			ServiceName: reg.ServiceName,
			GroupName:   r.group,
			ClusterName: r.cluster,
			Weight:      w,
			Enable:      true,
			Ephemeral:   true,
			Metadata:    instanceMetadata(reg),
		})
		if err != nil {
			return errutil.Explain(err, "discovery-nacos: update weight %q", reg.ServiceName)
		}
		if !ok {
			return errutil.Explain(nil, "discovery-nacos: update weight %q was rejected by the server", reg.ServiceName)
		}
		return nil
	})
}

// Nacos's own metadata keys: the SDK has no dedicated fields for these
// attributes, so [Instance.Version], [Instance.Zone] and [Instance.Scheme]
// ride the metadata map under these keys, and the discovery read side
// restores Zone and Scheme to [discovery.Endpoint]'s fields.
const (
	metaKeyVersion = "version"
	metaKeyZone    = "zone"
	metaKeyScheme  = "scheme"
)

// instanceMetadata folds the instance's routing dimensions (version, zone,
// scheme) into the metadata map handed to Nacos: the SDK has no dedicated
// fields for them, and the discovery read side restores them from these
// keys.
func instanceMetadata(reg discovery.Instance) map[string]string {
	if reg.Version == "" && reg.Zone == "" && reg.Scheme == "" {
		return reg.Metadata
	}
	md := make(map[string]string, len(reg.Metadata)+3)
	for k, v := range reg.Metadata {
		md[k] = v
	}
	if reg.Version != "" {
		md[metaKeyVersion] = reg.Version
	}
	if reg.Zone != "" {
		md[metaKeyZone] = reg.Zone
	}
	if reg.Scheme != "" {
		md[metaKeyScheme] = reg.Scheme
	}
	return md
}
