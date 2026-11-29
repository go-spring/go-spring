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

package StarterNacos

import (
	"context"

	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/clients/config_client"
	"github.com/nacos-group/nacos-sdk-go/v2/clients/naming_client"
	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/model"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// ClientParam translates s into the SDK's client parameter block: the one
// place the connection settings (server, namespace, credentials, timeout, TLS)
// become constant.ClientConfig + ServerConfigs. It touches no network.
//
// The shared tls.* block maps onto the SDK's TLS option only when enabled, so
// an untouched config behaves exactly as before.
func ClientParam(s Settings) (vo.NacosClientParam, error) {
	host, port, err := netutil.SplitHostPort(s.Server)
	if err != nil {
		return vo.NacosClientParam{}, errutil.Explain(err, "nacos: parse server %q", s.Server)
	}
	opts := []constant.ClientOption{
		constant.WithNamespaceId(s.Namespace),
		constant.WithTimeoutMs(s.TimeoutMs),
		constant.WithUsername(s.Username),
		constant.WithPassword(s.Password),
		constant.WithNotLoadCacheAtStart(true),
	}
	if s.TLS.Enabled {
		opts = append(opts, constant.WithTLS(constant.TLSConfig{
			Appointed:          true,
			Enable:             true,
			TrustAll:           s.TLS.InsecureSkipVerify,
			CaFile:             s.TLS.CAFile,
			CertFile:           s.TLS.CertFile,
			KeyFile:            s.TLS.KeyFile,
			ServerNameOverride: s.TLS.ServerName,
		}))
	}
	return vo.NacosClientParam{
		ClientConfig:  constant.NewClientConfig(opts...),
		ServerConfigs: []constant.ServerConfig{*constant.NewServerConfig(host, port)},
	}, nil
}

// ConfigClient is our concrete Nacos CONFIG client: the SDK calls the config
// provider and the governance source drive, with context explicit so a future
// interceptor can wrap them. It is a STRUCT, not an interface: callers hold
// *ConfigClient and tests stub its methods with gs-mock's struct-method mocking
// (receiver first, ctx second).
type ConfigClient struct {
	raw config_client.IConfigClient
}

// NewConfigClient builds a Nacos CONFIG client from s. The caller owns the
// client and closes it; this adapter holds no state and registers no bean.
func NewConfigClient(s Settings) (*ConfigClient, error) {
	param, err := ClientParam(s)
	if err != nil {
		return nil, err
	}
	raw, err := clients.NewConfigClient(param)
	if err != nil {
		return nil, errutil.Explain(err, "nacos: create config client for %s failed", s.Server)
	}
	return &ConfigClient{raw: raw}, nil
}

// GetConfig reads one dataId's content.
func (c *ConfigClient) GetConfig(_ context.Context, param vo.ConfigParam) (string, error) {
	return c.raw.GetConfig(param)
}

// ListenConfig installs the change listener carried by param.OnChange.
func (c *ConfigClient) ListenConfig(_ context.Context, param vo.ConfigParam) error {
	return c.raw.ListenConfig(param)
}

// CancelListenConfig removes a listener installed by [ConfigClient.ListenConfig].
func (c *ConfigClient) CancelListenConfig(_ context.Context, param vo.ConfigParam) error {
	return c.raw.CancelListenConfig(param)
}

// Close stops the client's listeners and polling. It is the bean destructor's
// call.
func (c *ConfigClient) Close() error {
	c.raw.CloseClient()
	return nil
}

// NamingClient is our concrete Nacos NAMING client — the service registry and
// discovery half. Struct, not interface, for the same reasons as [ConfigClient].
type NamingClient struct {
	raw *naming_client.NamingClient
}

// NewNamingClient builds a Nacos NAMING client from s. The SDK returns an
// interface; its concrete *NamingClient is what the capability starters drive,
// so the assertion is checked here rather than at each call site.
func NewNamingClient(s Settings) (*NamingClient, error) {
	param, err := ClientParam(s)
	if err != nil {
		return nil, err
	}
	ic, err := clients.NewNamingClient(param)
	if err != nil {
		return nil, errutil.Explain(err, "nacos: create naming client for %s failed", s.Server)
	}
	raw, _ := ic.(*naming_client.NamingClient)
	if raw == nil {
		return nil, errutil.Explain(nil, "nacos: naming client is not the concrete *NamingClient")
	}
	return &NamingClient{raw: raw}, nil
}

// RegisterInstance publishes one instance.
func (c *NamingClient) RegisterInstance(_ context.Context, p vo.RegisterInstanceParam) (bool, error) {
	return c.raw.RegisterInstance(p)
}

// DeregisterInstance removes one instance.
func (c *NamingClient) DeregisterInstance(_ context.Context, p vo.DeregisterInstanceParam) (bool, error) {
	return c.raw.DeregisterInstance(p)
}

// UpdateInstance re-publishes one instance with new fields (weight included).
func (c *NamingClient) UpdateInstance(_ context.Context, p vo.UpdateInstanceParam) (bool, error) {
	return c.raw.UpdateInstance(p)
}

// SelectInstances lists the instances a query matches.
func (c *NamingClient) SelectInstances(_ context.Context, p vo.SelectInstancesParam) ([]model.Instance, error) {
	return c.raw.SelectInstances(p)
}

// Subscribe registers a push listener; the subscription lives until
// [NamingClient.Unsubscribe] or the client closes.
func (c *NamingClient) Subscribe(_ context.Context, p *vo.SubscribeParam) error {
	return c.raw.Subscribe(p)
}

// Unsubscribe removes a push listener.
func (c *NamingClient) Unsubscribe(_ context.Context, p *vo.SubscribeParam) error {
	c.raw.Unsubscribe(p)
	return nil
}

// GetAllServicesInfo lists the services a namespace/group holds.
func (c *NamingClient) GetAllServicesInfo(_ context.Context, p vo.GetAllServiceInfoParam) (model.ServiceList, error) {
	return c.raw.GetAllServicesInfo(p)
}

// Probe checks that the server answers one service listing — the fail-fast
// startup check a capability starter runs when its `ping` switch is on.
// namespace/group are the capability's own scoping, supplied by the caller.
func (c *NamingClient) Probe(_ context.Context, namespace, group string) error {
	if _, err := c.raw.GetAllServicesInfo(vo.GetAllServiceInfoParam{
		NameSpace: namespace, GroupName: group, PageNo: 1, PageSize: 1,
	}); err != nil {
		return errutil.Explain(err, "nacos: startup probe failed (namespace %q, group %q)", namespace, group)
	}
	return nil
}

// Close stops the client. It is the bean destructor's call.
func (c *NamingClient) Close() error {
	c.raw.CloseClient()
	return nil
}
