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

// applyOptions seeds the options the way dubbo.NewInstance does and applies
// opts, so tests can inspect the result without creating an Instance.
func applyOptions(t *testing.T, opts ...dubbo.InstanceOption) *dubbo.InstanceOptions {
	t.Helper()
	o := &dubbo.InstanceOptions{
		Application: global.DefaultApplicationConfig(),
		Protocols:   make(map[string]*global.ProtocolConfig),
	}
	for _, opt := range opts {
		opt(o)
	}
	return o
}

// TestGlobalConfigDefaults: the whole global block is optional, so an empty
// storage must still bind a usable config. This is the contract that lets a
// process configure servers only.
func TestGlobalConfigDefaults(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{}))
	var c GlobalConfig
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Name).Equal("go-spring")
	assert.String(t, c.ConfigFile).Equal("")
	opts, err := c.InstanceOptions()
	assert.That(t, err).Nil()
	assert.Number(t, len(opts)).Equal(1)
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

	c := GlobalConfig{Name: "from-spring", ConfigFile: path}
	opts, err := c.InstanceOptions()
	assert.That(t, err).Nil()
	o := applyOptions(t, opts...)
	assert.String(t, o.Application.Name).Equal("from-file")
	assert.Number(t, len(o.Protocols)).Equal(1)
	assert.That(t, o.Metrics != nil && o.Metrics.Enable != nil && *o.Metrics.Enable).Equal(true)
}

// TestGlobalConfigNativeFileMissing: a missing or malformed file fails at
// construction, naming the path.
func TestGlobalConfigNativeFileMissing(t *testing.T) {
	c := GlobalConfig{ConfigFile: filepath.Join(t.TempDir(), "nope.yaml")}
	_, err := c.InstanceOptions()
	assert.Error(t, err).Matches("nope.yaml")

	bad := filepath.Join(t.TempDir(), "bad.yaml")
	assert.That(t, os.WriteFile(bad, []byte("dubbo: [unclosed"), 0o600)).Nil()
	_, err = GlobalConfig{ConfigFile: bad}.InstanceOptions()
	assert.Error(t, err).Matches("bad.yaml")
}

// TestGlobalConfigOverride binds the documented key.
func TestGlobalConfigOverride(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"name": "greeter",
	}))
	var c GlobalConfig
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Name).Equal("greeter")
}

// TestServerConfigDefaults pins the "only addr is required" contract.
func TestServerConfigDefaults(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr": "127.0.0.1:20000",
	}))
	var c ServerConfig
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal("127.0.0.1:20000")
	assert.String(t, c.Protocol).Equal("tri")
	assert.String(t, c.RegisterFunc).Equal("")
}

// TestServerConfigRegisterFuncOverride binds the per-server register-func
// selection: the entry names the RegisterFunc bean it uses.
func TestServerConfigRegisterFuncOverride(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr":          "127.0.0.1:20000",
		"register-func": "apiRegister",
	}))
	var c ServerConfig
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.RegisterFunc).Equal("apiRegister")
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
		_, err := serverProtocol("api", ServerConfig{Addr: addr}, GlobalConfig{})
		assert.Error(t, err).Matches("addr")
	}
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
	proto, err := serverProtocol("api", ServerConfig{Addr: "127.0.0.1:20000", Protocol: "tri"}, GlobalConfig{ConfigFile: path})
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
	_, err := serverProtocol("api", ServerConfig{Addr: "127.0.0.1:20000"}, GlobalConfig{ConfigFile: path})
	assert.Error(t, err).Matches("more than one")
}
