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
	"errors"
	"testing"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/clients/naming_client"
	"github.com/nacos-group/nacos-sdk-go/v2/model"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"

	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/testing/assert"
)

// TestClientParamMapsSettings pins the translation into the SDK's parameter
// block: host:port split, namespace/credentials/timeout copied, cache load
// disabled, and TLS mapped only when enabled.
func TestClientParamMapsSettings(t *testing.T) {
	p, err := ClientParam(Settings{
		Servers:   []string{"10.0.0.1:8848"},
		Namespace: "ns",
		Username:  "u",
		Password:  "p",
		Timeout:   3 * time.Second,
	})
	assert.That(t, err).Nil()
	assert.Number(t, len(p.ServerConfigs)).Equal(1)
	assert.String(t, p.ServerConfigs[0].IpAddr).Equal("10.0.0.1")
	assert.Number(t, int64(p.ServerConfigs[0].Port)).Equal(8848)
	assert.String(t, p.ClientConfig.NamespaceId).Equal("ns")
	assert.String(t, p.ClientConfig.Username).Equal("u")
	assert.String(t, p.ClientConfig.Password).Equal("p")
	assert.Number(t, int64(p.ClientConfig.TimeoutMs)).Equal(3000)
	assert.That(t, p.ClientConfig.NotLoadCacheAtStart).True()
	assert.That(t, p.ClientConfig.TLSCfg.Enable).False()

	p, err = ClientParam(Settings{
		Servers: []string{"10.0.0.1:8848"},
		TLS:     security.TLSConfig{Enabled: true, CAFile: "/ca.pem", ServerName: "nacos"},
	})
	assert.That(t, err).Nil()
	assert.That(t, p.ClientConfig.TLSCfg.Enable).True()
	assert.That(t, p.ClientConfig.TLSCfg.Appointed).True()
	assert.String(t, p.ClientConfig.TLSCfg.CaFile).Equal("/ca.pem")
	assert.String(t, p.ClientConfig.TLSCfg.ServerNameOverride).Equal("nacos")
}

// TestClientParamRejectsBadServer pins the boundary: a server without a port is
// a construction error, not a silent dial to nowhere.
func TestClientParamRejectsBadServer(t *testing.T) {
	_, err := ClientParam(Settings{Servers: []string{"nacos"}})
	assert.Error(t, err).Matches("parse server")
}

// TestClientParamMultipleServers pins the cluster form: every address becomes
// its own ServerConfig, and the server-level options apply to each of them.
func TestClientParamMultipleServers(t *testing.T) {
	p, err := ClientParam(Settings{
		Servers:     []string{"10.0.0.1:8848", "10.0.0.2:8848"},
		Scheme:      "https",
		ContextPath: "/custom",
		GRPCPort:    9848,
	})
	assert.That(t, err).Nil()
	assert.Number(t, len(p.ServerConfigs)).Equal(2)
	assert.String(t, p.ServerConfigs[0].IpAddr).Equal("10.0.0.1")
	assert.String(t, p.ServerConfigs[1].IpAddr).Equal("10.0.0.2")
	for _, sc := range p.ServerConfigs {
		assert.String(t, sc.Scheme).Equal("https")
		assert.String(t, sc.ContextPath).Equal("/custom")
		assert.Number(t, int64(sc.GrpcPort)).Equal(9848)
	}
}

// TestClientParamKeepsSDKDefaults pins the "empty means SDK default" contract:
// unset knobs are not mapped at all, so the SDK's own defaults survive — its
// file locations under the working directory, info level, and a 10s timeout.
func TestClientParamKeepsSDKDefaults(t *testing.T) {
	p, err := ClientParam(Settings{Servers: []string{"10.0.0.1:8848"}})
	assert.That(t, err).Nil()
	assert.Number(t, len(p.ServerConfigs)).Equal(1)
	assert.String(t, p.ServerConfigs[0].Scheme).Equal("http")
	assert.String(t, p.ServerConfigs[0].ContextPath).Equal("/nacos")
	assert.Number(t, int64(p.ServerConfigs[0].GrpcPort)).Equal(0)
	assert.String(t, p.ClientConfig.LogLevel).Equal("info")
	assert.Number(t, int64(p.ClientConfig.TimeoutMs)).Equal(10000)
}

// TestClientParamMapsSDKFiles pins the writable-location knobs: set values reach
// the SDK client config verbatim.
func TestClientParamMapsSDKFiles(t *testing.T) {
	p, err := ClientParam(Settings{
		Servers:  []string{"10.0.0.1:8848"},
		LogDir:   "/var/log/nacos",
		CacheDir: "/var/cache/nacos",
		LogLevel: "warn",
	})
	assert.That(t, err).Nil()
	assert.String(t, p.ClientConfig.LogDir).Equal("/var/log/nacos")
	assert.String(t, p.ClientConfig.CacheDir).Equal("/var/cache/nacos")
	assert.String(t, p.ClientConfig.LogLevel).Equal("warn")
}

// TestClientParamRequiresAnAddress pins the boundary for a DIRECT caller (the
// binding path already rejects an empty block via `expr:"len($) > 0"`): an
// empty literal must not reach the SDK as zero ServerConfigs.
func TestClientParamRequiresAnAddress(t *testing.T) {
	_, err := ClientParam(Settings{})
	assert.Error(t, err).Matches("server")
}

// TestClientParamRejectsBadLogLevel pins format validation: the SDK silently
// falls back to info, so an unknown value must be caught here instead. The
// four accepted spellings are the SDK's own vocabulary.
func TestClientParamRejectsBadLogLevel(t *testing.T) {
	for _, level := range []string{"debug", "info", "warn", "error"} {
		_, err := ClientParam(Settings{Servers: []string{"10.0.0.1:8848"}, LogLevel: level})
		assert.That(t, err).Nil()
	}
	_, err := ClientParam(Settings{Servers: []string{"10.0.0.1:8848"}, LogLevel: "verbose"})
	assert.Error(t, err).Matches("log-level")
}

// fakeNaming is the narrow stand-in for the SDK naming client: it embeds the
// interface (nil is fine — only the overridden methods are reached) and
// overrides the two methods that carry logic of their own.
type fakeNaming struct {
	naming_client.INamingClient

	listErr  error
	unsubErr error

	called    bool
	namespace string
	group     string
}

func (f *fakeNaming) GetAllServicesInfo(p vo.GetAllServiceInfoParam) (model.ServiceList, error) {
	f.called = true
	f.namespace, f.group = p.NameSpace, p.GroupName
	return model.ServiceList{}, f.listErr
}

func (f *fakeNaming) Unsubscribe(*vo.SubscribeParam) error {
	return f.unsubErr
}

// TestProbeListsOneService pins the probe's shape: it is a one-entry service
// listing under the caller's namespace/group, and success means the server
// answered.
func TestProbeListsOneService(t *testing.T) {
	f := &fakeNaming{}
	err := (&NamingClient{raw: f}).Probe(context.Background(), "ns", "G")
	assert.That(t, err).Nil()
	assert.That(t, f.called).True()
	assert.String(t, f.namespace).Equal("ns")
	assert.String(t, f.group).Equal("G")
}

// TestProbeWrapsFailure pins the one place this layer adds context of its own:
// a probe failure names the probe and keeps the cause reachable for errors.Is.
func TestProbeWrapsFailure(t *testing.T) {
	cause := errors.New("boom")
	err := (&NamingClient{raw: &fakeNaming{listErr: cause}}).Probe(context.Background(), "ns", "G")
	assert.Error(t, err).Matches("startup probe failed")
	assert.That(t, errors.Is(err, cause)).True()
}

// TestUnsubscribePropagatesError pins that the SDK's unsubscribe error is not
// swallowed — the caller decides whether a failed cleanup matters.
func TestUnsubscribePropagatesError(t *testing.T) {
	cause := errors.New("gone")
	err := (&NamingClient{raw: &fakeNaming{unsubErr: cause}}).Unsubscribe(context.Background(), &vo.SubscribeParam{})
	assert.That(t, errors.Is(err, cause)).True()
}
