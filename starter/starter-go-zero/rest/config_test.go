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
package StarterGoZeroREST

import (
	"os"
	"path/filepath"
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestConfigDefaults pins the "only addr is required" contract. Name is not
// defaulted here: the native config file may own it, and RestConf falls back to
// "go-zero" only when neither the file nor the entry names the service.
func TestConfigDefaults(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr": "127.0.0.1:8888",
	}))
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal("127.0.0.1:8888")
	assert.String(t, c.Name).Equal("")
	assert.String(t, c.ConfigFile).Equal("")
	assert.String(t, c.RegisterFunc).Equal("")
}

// TestConfigOverrides binds every key to a non-default value.
func TestConfigOverrides(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{
		"addr":          ":9000",
		"name":          "greet",
		"config-file":   "etc/api.yaml",
		"register-func": "apiRegister",
	}))
	var c Config
	assert.That(t, conf.Bind(p, &c)).Nil()
	assert.String(t, c.Addr).Equal(":9000")
	assert.String(t, c.Name).Equal("greet")
	assert.String(t, c.ConfigFile).Equal("etc/api.yaml")
	assert.String(t, c.RegisterFunc).Equal("apiRegister")
}

// TestConfigAddrRequired: an empty block fails at bind, so a server can never
// come up on an address nobody configured.
func TestConfigAddrRequired(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.MapProperties(map[string]any{}))
	var c Config
	assert.Error(t, conf.Bind(p, &c)).Matches("addr")
}

// TestRestConfBadAddr: an Addr that is not host:port fails at construction.
func TestRestConfBadAddr(t *testing.T) {
	_, err := Config{Addr: "127.0.0.1"}.RestConf()
	assert.Error(t, err).Matches("go-zero rest: parse addr")

	_, err = Config{Addr: "127.0.0.1:http"}.RestConf()
	assert.Error(t, err).Matches("go-zero rest: invalid port")
}

// TestHostPort: an empty host means all interfaces (0.0.0.0), which go-zero's
// RestConf needs spelled out.
func TestHostPort(t *testing.T) {
	c := Config{Addr: ":8888"}
	host, port, err := c.hostPort()
	assert.That(t, err).Nil()
	assert.String(t, host).Equal("0.0.0.0")
	assert.Number(t, port).Equal(8888)
}

// TestRestConfNativeDefaults: without a file the native RestConf still gets
// go-zero's documented defaults, since that is what go-zero's own conf loader
// does. Timeout and MaxBytes are pinned as representatives.
func TestRestConfNativeDefaults(t *testing.T) {
	rc, err := Config{Addr: "127.0.0.1:8888"}.RestConf()
	assert.That(t, err).Nil()
	assert.String(t, rc.Name).Equal("go-zero")
	assert.String(t, rc.Host).Equal("127.0.0.1")
	assert.Number(t, rc.Port).Equal(8888)
	assert.Number(t, rc.Timeout).Equal(int64(3000))
	assert.Number(t, rc.MaxBytes).Equal(int64(1048576))
	assert.That(t, rc.Middlewares.Log).True()
}

// TestRestConfNativeFile: the native file is loaded with go-zero's own loader,
// so its key names, embedded fields and defaults behave as documented. The
// entry still owns the endpoint, and an explicit name overrides the file.
func TestRestConfNativeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.yaml")
	body := `Name: from-file
Host: 0.0.0.0
Port: 9999
Timeout: 1234
CertFile: server.crt
KeyFile: server.key
`
	assert.That(t, os.WriteFile(path, []byte(body), 0o600)).Nil()

	rc, err := Config{Addr: "127.0.0.1:8888", ConfigFile: path}.RestConf()
	assert.That(t, err).Nil()
	assert.String(t, rc.Name).Equal("from-file")
	assert.String(t, rc.Host).Equal("127.0.0.1")
	assert.Number(t, rc.Port).Equal(8888)
	assert.Number(t, rc.Timeout).Equal(int64(1234))
	assert.Number(t, rc.MaxBytes).Equal(int64(1048576))
	assert.String(t, rc.CertFile).Equal("server.crt")

	// The entry's name is explicit configuration and wins over the file.
	rc, err = Config{Addr: "127.0.0.1:8888", Name: "entry-name", ConfigFile: path}.RestConf()
	assert.That(t, err).Nil()
	assert.String(t, rc.Name).Equal("entry-name")
}

// TestRestConfNativeFileMissing: a missing or malformed file fails at
// construction, naming the path.
func TestRestConfNativeFileMissing(t *testing.T) {
	_, err := Config{Addr: "127.0.0.1:8888", ConfigFile: filepath.Join(t.TempDir(), "nope.yaml")}.RestConf()
	assert.Error(t, err).Matches("nope.yaml")

	bad := filepath.Join(t.TempDir(), "bad.yaml")
	assert.That(t, os.WriteFile(bad, []byte("Host: [unclosed"), 0o600)).Nil()
	_, err = Config{Addr: "127.0.0.1:8888", ConfigFile: bad}.RestConf()
	assert.Error(t, err).Matches("bad.yaml")
}
