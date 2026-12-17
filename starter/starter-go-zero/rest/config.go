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
	"net"
	"strconv"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/stdlib/errutil"
)

// Config is the go-zero rest server's endpoint and configuration, bound from
// ${spring.go-zero-rest}. There is one rest server per process, so the key has
// no instance name.
//
// Addr is the one key the starter requires: the server does not exist without
// an endpoint. Everything the native rest.RestConf carries — the service name,
// timeouts, TLS, max connections/bytes, the built-in middleware switches and
// the tracing/metrics agents — comes from the native config file, not from
// parallel Go-Spring keys.
type Config struct {
	// Driver names the [Driver] bean that assembles the server, selected by
	// bean name. There is one server per process, so the key is family-level;
	// empty means the single Driver bean in the container — fine while the
	// bundled [DefaultDriver] is the only one, an error once the application
	// contributes its own. Naming a bean that does not exist fails
	// construction.
	Driver string `value:"${driver:=}"`

	// Addr is the listen address, host:port. An empty host means all
	// interfaces (0.0.0.0).
	Addr string `value:"${addr}" expr:"$ != ''"`

	// Name overrides the native RestConf.Name. Empty leaves the file's name in
	// place; when neither is set the starter uses "go-zero".
	Name string `value:"${name:=}"`

	// ConfigFile names a native go-zero configuration file (.yaml, .yml,
	// .json, .json5 or .toml). It is loaded with go-zero's own conf.Load, so
	// the file gets go-zero's documented defaults and the same key names the
	// framework documents. Addr still owns the endpoint: the file's Host and
	// Port are replaced by Addr.
	//
	// The file is the one path for RestConf. There is no second, code-level
	// mirror of its fields; a value that needs to be computed at runtime
	// belongs in a rest.RunOption handed to [NewServer] by the [Driver], not
	// in a starter key.
	ConfigFile string `value:"${config-file:=}"`
}

// hostPort splits Addr into the host and port go-zero's RestConf expects. An
// empty host means all interfaces, which go-zero spells 0.0.0.0.
func (c Config) hostPort() (string, int, error) {
	host, port, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return "", 0, errutil.Explain(err, "go-zero rest: parse addr %q", c.Addr)
	}
	if host == "" {
		host = "0.0.0.0"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n > 65535 {
		return "", 0, errutil.Explain(err, "go-zero rest: invalid port %q in addr %q", port, c.Addr)
	}
	return host, n, nil
}

// RestConf builds the native rest.RestConf from the config file (or go-zero's
// defaults when no file is configured) and this entry's endpoint.
//
// Loading through conf.Load is deliberate: it is the same loader go-zero's own
// main uses, so json tags, embedded ServiceConf fields and `json:"default=..."`
// values all behave exactly as documented. A file that does not parse stops
// construction with its path in the error.
func (c Config) RestConf() (rest.RestConf, error) {
	var rc rest.RestConf
	if c.ConfigFile != "" {
		if err := conf.Load(c.ConfigFile, &rc); err != nil {
			return rest.RestConf{}, errutil.Explain(err, "go-zero rest: load config %s", c.ConfigFile)
		}
	} else if err := conf.FillDefault(&rc); err != nil {
		return rest.RestConf{}, errutil.Explain(err, "go-zero rest: apply defaults")
	}

	host, port, err := c.hostPort()
	if err != nil {
		return rest.RestConf{}, err
	}
	rc.Host, rc.Port = host, port
	if c.Name != "" {
		rc.Name = c.Name
	}
	if rc.Name == "" {
		rc.Name = "go-zero"
	}
	return rc, nil
}
