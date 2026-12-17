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

package StarterDubbo

import (
	"os"
	"path/filepath"
	"testing"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/global"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// applyOption seeds the options the way dubbo.NewInstance does and applies opt,
// so tests can inspect the result without creating an Instance.
func applyOption(t *testing.T, opt dubbo.InstanceOption) *dubbo.InstanceOptions {
	t.Helper()
	o := &dubbo.InstanceOptions{
		Application: global.DefaultApplicationConfig(),
		Protocols:   make(map[string]*global.ProtocolConfig),
	}
	opt(o)
	return o
}

// nativeOptions parses the file into dubbo-go's InstanceOptions without
// validating it, the way a server sees it: protocols, to pick the entry
// matching its kind, and provider, because Instance.NewServer does not pass
// the instance's provider config to the server it builds.
func nativeOptions(t *testing.T, path string) *dubbo.InstanceOptions {
	t.Helper()
	n, err := loadConfigFile(path)
	assert.That(t, err).Nil()
	var opts dubbo.InstanceOptions
	assert.That(t, n.decode(&opts)).Nil()
	return &opts
}

// TestGlobalConfigRequired: there is no default config file, so an empty block
// is a wiring error.
func TestGlobalConfigRequired(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{}))
	var c GlobalConfig
	assert.Error(t, conf.Bind(p, &c)).Matches("config-file")
}

// TestGlobalConfigEmptyFile: an empty value is not a config file either; the
// binding rejects it, so construction never sees "".
func TestGlobalConfigEmptyFile(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"config-file": "",
	}))
	var c GlobalConfig
	assert.Error(t, conf.Bind(p, &c)).Matches("ConfigFile")
}

// TestGlobalConfigBound binds the required key.
func TestGlobalConfigBound(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"config-file": "conf/dubbogo.yaml",
	}))
	var c GlobalConfig
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.ConfigFile).Equal("conf/dubbogo.yaml")
}

// TestGlobalConfigNativeFile: the native dubbogo.yaml is layered over the
// starter defaults without field translation. Its protocols section stays on
// the instance (clients use it); each server replaces it with the one entry its
// own kind selects.
func TestGlobalConfigNativeFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dubbogo.yaml")
	body := `dubbo:
  application:
    name: from-file
  protocols:
    tri:
      name: tri
      port: 9999
  metrics:
    enable: true
`
	assert.That(t, os.WriteFile(path, []byte(body), 0o600)).Nil()

	file, err := loadConfigFile(path)
	assert.That(t, err).Nil()
	o := applyOption(t, func(o *dubbo.InstanceOptions) { _ = file.decode(o) })
	assert.String(t, o.Application.Name).Equal("from-file")
	assert.Number(t, len(o.Protocols)).Equal(1)
	assert.That(t, o.Metrics != nil && o.Metrics.Enable != nil && *o.Metrics.Enable).Equal(true)
}

// TestGlobalConfigNativeFileNoName: dubbo-go would default the application name
// to "dubbo.io"; the starter rejects the file instead of accepting an identity
// the application never declared.
func TestGlobalConfigNativeFileNoName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dubbogo.yaml")
	body := `dubbo:
  protocols:
    tri:
      name: tri
`
	assert.That(t, os.WriteFile(path, []byte(body), 0o600)).Nil()
	_, err := newInstanceBundle(GlobalConfig{ConfigFile: path})
	assert.Error(t, err).Matches("application.name")
}

// TestGlobalConfigNativeFileMissing: a missing or malformed file fails at
// construction, naming the path.
func TestGlobalConfigNativeFileMissing(t *testing.T) {
	_, err := newInstanceBundle(GlobalConfig{ConfigFile: filepath.Join(t.TempDir(), "nope.yaml")})
	assert.Error(t, err).Matches("nope.yaml")

	bad := filepath.Join(t.TempDir(), "bad.yaml")
	assert.That(t, os.WriteFile(bad, []byte("dubbo: [unclosed"), 0o600)).Nil()
	_, err = newInstanceBundle(GlobalConfig{ConfigFile: bad})
	assert.Error(t, err).Matches("bad.yaml")
}

// TestServerConfigBound: addr and protocol are both required and bind as given;
// driver stays optional (empty = the single Driver bean).
func TestServerConfigBound(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr":     "127.0.0.1:20000",
		"protocol": "dubbo",
	}))
	var c ServerConfig
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal("127.0.0.1:20000")
	assert.String(t, c.Protocol).Equal("dubbo")
	assert.String(t, c.Driver).Equal("")
}

// TestServerConfigProtocolRequired: no default protocol — the entry states the
// wire protocol explicitly.
func TestServerConfigProtocolRequired(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr": "127.0.0.1:20000",
	}))
	var c ServerConfig
	assert.Error(t, conf.Bind(p, &c)).Matches("protocol")
}

// TestServerConfigDriverOverride binds the per-server driver selection — the
// entry names the Driver bean it uses — and the family-level default-driver an
// entry with no key of its own inherits.
func TestServerConfigDriver(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr":     "127.0.0.1:20000",
		"protocol": "tri",
		"driver":   "api",
	}))
	var c ServerConfig
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Driver).Equal("api")

	p = flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"spring.dubbo.server.default-driver": "corp",
		"addr":                               "127.0.0.1:20000",
		"protocol":                           "tri",
	}))
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Driver).Equal("corp")
}

// TestServerConfigAddrRequired: a server can never come up on an address
// nobody configured.
func TestServerConfigAddrRequired(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{}))
	var c ServerConfig
	assert.Error(t, conf.Bind(p, &c)).Matches("addr")
}

// TestServerProtocolAddrRejected: every malformed address fails when the
// protocol config is built, so a bad address stops construction.
func TestServerProtocolAddrRejected(t *testing.T) {
	for _, addr := range []string{"", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:70000", "127.0.0.1:http"} {
		_, err := serverProtocol(ServerConfig{Addr: addr}, nil)
		assert.Error(t, err).Matches("addr")
	}
}

// TestServerProtocolDefaults: without an entry of this kind — no protocols
// table at all, or one declaring another kind — the server starts from
// dubbo-go's defaults, with the entry still supplying endpoint and id.
func TestServerProtocolDefaults(t *testing.T) {
	for name, opts := range map[string]*dubbo.InstanceOptions{
		"nil options": nil,
		"other kind": {Protocols: map[string]*global.ProtocolConfig{
			"dubbo": {Name: "dubbo", Port: "20880"},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			proto, err := serverProtocol(ServerConfig{Addr: "127.0.0.1:20000", Protocol: "tri"}, opts)
			assert.That(t, err).Nil()
			assert.String(t, proto.Name).Equal("tri")
			assert.String(t, proto.Ip).Equal("127.0.0.1")
			assert.String(t, proto.Port).Equal("20000")
			assert.That(t, proto.TripleConfig != nil).Equal(true)
		})
	}
}

// TestServerProtocolKeyWins: when the protocols map has the entry whose key is
// the kind, it wins over another entry that merely names the same kind, so a
// precise key match is never reported as ambiguous.
func TestServerProtocolKeyWins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dubbogo.yaml")
	body := `dubbo:
  protocols:
    tri:
      name: tri
      triple:
        max-server-recv-msg-size: 1KiB
    alias:
      name: tri
      triple:
        max-server-recv-msg-size: 2KiB
`
	assert.That(t, os.WriteFile(path, []byte(body), 0o600)).Nil()
	opts := nativeOptions(t, path)
	proto, err := serverProtocol(ServerConfig{Addr: "127.0.0.1:20000", Protocol: "tri"}, opts)
	assert.That(t, err).Nil()
	assert.That(t, proto.TripleConfig != nil && proto.TripleConfig.MaxServerRecvMsgSize == "1KiB").Equal(true)
}

// TestServerProtocolFromNativeFile: the file's protocols entry tunes the
// server of the matching kind; the entry supplies the endpoint and the id.
func TestServerProtocolFromNativeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dubbogo.yaml")
	body := `dubbo:
  protocols:
    tri:
      name: tri
      triple:
        max-server-recv-msg-size: 4KiB
`
	assert.That(t, os.WriteFile(path, []byte(body), 0o600)).Nil()
	opts := nativeOptions(t, path)
	proto, err := serverProtocol(ServerConfig{Addr: "127.0.0.1:20000", Protocol: "tri"}, opts)
	assert.That(t, err).Nil()
	assert.String(t, proto.Name).Equal("tri")
	assert.String(t, proto.Ip).Equal("127.0.0.1")
	assert.String(t, proto.Port).Equal("20000")
	assert.That(t, proto.TripleConfig != nil && proto.TripleConfig.MaxServerRecvMsgSize == "4KiB").Equal(true)
}

// TestServerProtocolAmbiguousKind: two entries naming the same kind cannot both
// apply, so construction fails instead of picking one at random.
func TestServerProtocolAmbiguousKind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dubbogo.yaml")
	body := `dubbo:
  protocols:
    a:
      name: tri
    b:
      name: tri
`
	assert.That(t, os.WriteFile(path, []byte(body), 0o600)).Nil()
	opts := nativeOptions(t, path)
	_, err := serverProtocol(ServerConfig{Addr: "127.0.0.1:20000", Protocol: "tri"}, opts)
	assert.Error(t, err).Matches("more than one")
}
