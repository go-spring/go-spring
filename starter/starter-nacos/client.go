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

// Package StarterNacos is the shared Nacos adapter for the Nacos-backed
// starters (config, discovery, governance): the ONE definition of the server
// connection block ([Settings]) and of how the SDK's config and naming clients
// are built from it.
//
// It is a COMPONENT starter, not a leaf one: it declares no init(), registers
// no bean, and importing it is inert. A capability starter embeds [Settings]
// anonymously in its own config block — the fields bind FLAT, so callers keep
// configuring `server` (one address or a comma-separated list), `namespace`,
// credentials, `timeout`, server options, SDK file locations and `tls.*` at
// the enclosing level — and calls [NewConfigClient] / [NewNamingClient] from
// its own constructor. Each capability starter still owns and closes its
// client.
//
// Do not add capability policy here: dataIds, service groups, clusters and
// startup-probe switches belong to the capability that means them.
package StarterNacos

import (
	"context"
	"strings"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/clients/config_client"
	"github.com/nacos-group/nacos-sdk-go/v2/clients/naming_client"
	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/model"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// ClientParam translates s into the SDK's parameter block: the addresses become
// ServerConfigs, every other setting a ClientOption. It touches no network.
//
// The servers and log-level rules are enforced at binding by [Settings]. A
// zero-valued optional knob maps to nothing, keeping the SDK default.
func ClientParam(s Settings) (vo.NacosClientParam, error) {
	// Server-level options apply to every address alike.
	serverOpts := make([]constant.ServerOption, 0, 3)
	if s.Scheme != "" {
		serverOpts = append(serverOpts, constant.WithScheme(s.Scheme))
	}
	if s.ContextPath != "" {
		serverOpts = append(serverOpts, constant.WithContextPath(s.ContextPath))
	}
	if s.GRPCPort > 0 {
		serverOpts = append(serverOpts, constant.WithGrpcPort(s.GRPCPort))
	}
	servers := make([]constant.ServerConfig, 0, len(s.Servers))
	for _, addr := range s.Servers {
		host, port, err := netutil.SplitHostPort(addr)
		if err != nil {
			return vo.NacosClientParam{}, errutil.Explain(err, "nacos: parse server %q", addr)
		}
		servers = append(servers, *constant.NewServerConfig(host, port, serverOpts...))
	}

	opts := []constant.ClientOption{
		constant.WithNamespaceId(s.Namespace),
		constant.WithUsername(s.Username),
		constant.WithPassword(s.Password),
		// Start from the server's truth, never from a snapshot a previous
		// process may have left behind: NotLoadCacheAtStart skips cached
		// naming data at startup, DisableUseSnapShot makes a failed remote
		// config read an error instead of falling back to the local snapshot.
		constant.WithNotLoadCacheAtStart(true),
		constant.WithDisableUseSnapShot(true),
	}
	if s.Timeout > 0 {
		opts = append(opts, constant.WithTimeoutMs(uint64(s.Timeout/time.Millisecond)))
	}
	if s.LogDir != "" {
		opts = append(opts, constant.WithLogDir(s.LogDir))
	}
	if s.CacheDir != "" {
		opts = append(opts, constant.WithCacheDir(s.CacheDir))
	}
	if s.LogLevel != "" {
		opts = append(opts, constant.WithLogLevel(s.LogLevel))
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
		ServerConfigs: servers,
	}, nil
}

// ConfigClient is the Nacos CONFIG client the capability starters drive — the
// SDK calls behind the config provider and the governance rule source. It is a
// STRUCT, not an interface, so tests stub it with gs-mock's struct-method
// mocking (receiver first, ctx second). The SDK accepts no ctx; the explicit
// one is the seam a future interceptor would wrap.
//
// Per-call SDK errors are returned VERBATIM: only this layer's own boundaries
// ([ClientParam], [NamingClient.Probe]) add context. The capability layer is
// the one that knows what a call means (register, resolve, ...) and wraps it
// there — don't grow per-call annotations here.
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
		return nil, errutil.Explain(err, "nacos: create config client for %s failed", strings.Join(s.Servers, ","))
	}
	return &ConfigClient{raw: raw}, nil
}

// GetConfig reads one dataId's content.
func (c *ConfigClient) GetConfig(_ context.Context, param vo.ConfigParam) (string, error) {
	return c.raw.GetConfig(param)
}

// PublishConfig writes one dataId's content. It is the SDK's gRPC publish path,
// so it works on both Nacos 2.x and 3.x (3.2+ removed the v1 HTTP API).
func (c *ConfigClient) PublishConfig(_ context.Context, param vo.ConfigParam) (bool, error) {
	return c.raw.PublishConfig(param)
}

// Publish writes one dataId's content and fails when the server reports the
// write was not applied. It is [ConfigClient.PublishConfig] for callers that
// touch nothing else of the SDK, such as the examples: the data id, the group
// and the content go in as plain strings.
func (c *ConfigClient) Publish(_ context.Context, dataID, group, content string) error {
	ok, err := c.raw.PublishConfig(vo.ConfigParam{DataId: dataID, Group: group, Content: content})
	if err != nil {
		return err
	}
	if !ok {
		return errutil.Explain(nil, "nacos: publish %s returned false", dataID)
	}
	return nil
}

// DeleteConfig removes one dataId.
func (c *ConfigClient) DeleteConfig(_ context.Context, param vo.ConfigParam) (bool, error) {
	return c.raw.DeleteConfig(param)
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
// call; the SDK reports no error, so the nil return is always true.
func (c *ConfigClient) Close() error {
	c.raw.CloseClient()
	return nil
}

// NamingClient is the Nacos NAMING client — the registry and discovery half.
// Struct, not interface, for the same mocking seam as [ConfigClient]; the
// wrapped SDK client stays its interface, which already covers every method
// used here.
type NamingClient struct {
	raw naming_client.INamingClient
}

// NewNamingClient builds a Nacos NAMING client from s. The caller owns the
// client and closes it.
func NewNamingClient(s Settings) (*NamingClient, error) {
	param, err := ClientParam(s)
	if err != nil {
		return nil, err
	}
	raw, err := clients.NewNamingClient(param)
	if err != nil {
		return nil, errutil.Explain(err, "nacos: create naming client for %s failed", strings.Join(s.Servers, ","))
	}
	return &NamingClient{raw: raw}, nil
}

// RegisterInstance publishes one instance.
func (c *NamingClient) RegisterInstance(_ context.Context, param vo.RegisterInstanceParam) (bool, error) {
	return c.raw.RegisterInstance(param)
}

// DeregisterInstance removes one instance.
func (c *NamingClient) DeregisterInstance(_ context.Context, param vo.DeregisterInstanceParam) (bool, error) {
	return c.raw.DeregisterInstance(param)
}

// UpdateInstance re-publishes one instance with new fields (weight included).
func (c *NamingClient) UpdateInstance(_ context.Context, param vo.UpdateInstanceParam) (bool, error) {
	return c.raw.UpdateInstance(param)
}

// SelectInstances lists the instances a query matches.
func (c *NamingClient) SelectInstances(_ context.Context, param vo.SelectInstancesParam) ([]model.Instance, error) {
	return c.raw.SelectInstances(param)
}

// Subscribe registers a push listener; the subscription lives until
// [NamingClient.Unsubscribe] or the client closes.
func (c *NamingClient) Subscribe(_ context.Context, param *vo.SubscribeParam) error {
	return c.raw.Subscribe(param)
}

// Unsubscribe removes a push listener installed by [NamingClient.Subscribe].
func (c *NamingClient) Unsubscribe(_ context.Context, param *vo.SubscribeParam) error {
	return c.raw.Unsubscribe(param)
}

// GetAllServicesInfo lists the services a namespace/group holds.
func (c *NamingClient) GetAllServicesInfo(_ context.Context, param vo.GetAllServiceInfoParam) (model.ServiceList, error) {
	return c.raw.GetAllServicesInfo(param)
}

// Probe lists one service: the fail-fast startup check a capability starter
// runs when its `ping` switch is on. namespace/group are the capability's own
// scoping, supplied by the caller.
func (c *NamingClient) Probe(_ context.Context, namespace, group string) error {
	if _, err := c.raw.GetAllServicesInfo(vo.GetAllServiceInfoParam{
		NameSpace: namespace, GroupName: group, PageNo: 1, PageSize: 1,
	}); err != nil {
		return errutil.Explain(err, "nacos: startup probe failed (namespace %q, group %q)", namespace, group)
	}
	return nil
}

// Close stops the client. It is the bean destructor's call; the SDK reports no
// error, so the nil return is always true.
func (c *NamingClient) Close() error {
	c.raw.CloseClient()
	return nil
}
