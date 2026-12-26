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
package StarterGoZeroZRPC

import (
	"os"
	"path/filepath"
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestConfigDefaults pins the "only addr is required" contract. Name is not
// defaulted here: the native config file may own it, and RpcServerConf falls
// back to "go-zero" only when neither the file nor the entry names the service.
func TestConfigDefaults(t *testing.T) {
	p := flatten.MapProperties(map[string]any{
		"addr": "127.0.0.1:8081",
	})
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal("127.0.0.1:8081")
	assert.String(t, c.Name).Equal("")
	assert.String(t, c.ConfigFile).Equal("")
}

// TestConfigOverrides binds every key to a non-default value.
func TestConfigOverrides(t *testing.T) {
	p := flatten.MapProperties(map[string]any{
		"addr":        "0.0.0.0:9000",
		"name":        "greet-rpc",
		"config-file": "etc/greet.yaml",
	})
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal("0.0.0.0:9000")
	assert.String(t, c.Name).Equal("greet-rpc")
	assert.String(t, c.ConfigFile).Equal("etc/greet.yaml")
}

// TestConfigAddrRequired: an empty block fails at bind, so a server can never
// come up on an address nobody configured.
func TestConfigAddrRequired(t *testing.T) {
	p := flatten.MapProperties(map[string]any{})
	var c Config
	assert.Error(t, conf.Bind(p, &c)).Matches("addr")
}

// TestRpcServerConfBadAddr: an Addr that is not host:port or names an invalid
// port fails at construction, matching the rest starter.
func TestRpcServerConfBadAddr(t *testing.T) {
	_, err := Config{Addr: "127.0.0.1"}.RpcServerConf()
	assert.Error(t, err).Matches("go-zero zrpc: parse addr")

	_, err = Config{Addr: "127.0.0.1:http"}.RpcServerConf()
	assert.Error(t, err).Matches("go-zero zrpc: invalid port")

	_, err = Config{Addr: ":99999"}.RpcServerConf()
	assert.Error(t, err).Matches("go-zero zrpc: invalid port")
}

// TestRpcServerConfNativeDefaults: without a file the native RpcServerConf
// still gets go-zero's documented defaults, since that is what go-zero's own
// conf loader does. Health and Timeout are pinned as representatives.
func TestRpcServerConfNativeDefaults(t *testing.T) {
	rc, err := Config{Addr: ":8081"}.RpcServerConf()
	assert.That(t, err).Nil()
	assert.String(t, rc.Name).Equal("go-zero")
	assert.String(t, rc.ListenOn).Equal(":8081")
	assert.That(t, rc.Health).True()
	assert.Number(t, rc.Timeout).Equal(int64(2000))
}

// TestRpcServerConfNativeFile: the native file is loaded with go-zero's own
// loader, so etcd registration, health and timeouts are configuration, not
// starter keys. The entry still owns the endpoint, and an explicit name
// overrides the file.
func TestRpcServerConfNativeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "greet.yaml")
	body := `Name: from-file
ListenOn: 0.0.0.0:9999
Timeout: 1234
Health: false
Etcd:
  Hosts:
    - 127.0.0.1:2379
  Key: greet.rpc
`
	assert.That(t, os.WriteFile(path, []byte(body), 0o600)).Nil()

	rc, err := Config{Addr: "127.0.0.1:8081", ConfigFile: path}.RpcServerConf()
	assert.That(t, err).Nil()
	assert.String(t, rc.Name).Equal("from-file")
	assert.String(t, rc.ListenOn).Equal("127.0.0.1:8081")
	assert.Number(t, rc.Timeout).Equal(int64(1234))
	assert.That(t, rc.Health).False()
	assert.That(t, rc.HasEtcd()).True()
	assert.String(t, rc.Etcd.Key).Equal("greet.rpc")

	rc, err = Config{Addr: "127.0.0.1:8081", Name: "entry-name", ConfigFile: path}.RpcServerConf()
	assert.That(t, err).Nil()
	assert.String(t, rc.Name).Equal("entry-name")
}

// TestRpcServerConfNativeFileMissing: a missing or malformed file fails at
// construction, naming the path.
func TestRpcServerConfNativeFileMissing(t *testing.T) {
	_, err := Config{Addr: "127.0.0.1:8081", ConfigFile: filepath.Join(t.TempDir(), "nope.yaml")}.RpcServerConf()
	assert.Error(t, err).Matches("nope.yaml")

	bad := filepath.Join(t.TempDir(), "bad.yaml")
	assert.That(t, os.WriteFile(bad, []byte("ListenOn: [unclosed"), 0o600)).Nil()
	_, err = Config{Addr: "127.0.0.1:8081", ConfigFile: bad}.RpcServerConf()
	assert.Error(t, err).Matches("bad.yaml")
}
