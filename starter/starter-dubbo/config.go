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
	"net"
	"os"
	"strconv"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"github.com/knadh/koanf"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/rawbytes"
	"go-spring.org/stdlib/errutil"
)

// GlobalConfig is the process-level dubbo instance, bound from
// ${spring.dubbo.global}. One instance serves every server in the process and
// carries the global capabilities dubbo-go clones into each of them.
type GlobalConfig struct {
	// ConfigFile names a native dubbogo.yaml. Its dubbo: block is unmarshaled
	// straight into dubbo-go's InstanceOptions — no field-by-field translation —
	// so the application identity, registries, config center, metadata report,
	// metrics, otel, TLS, shutdown, logger, provider/consumer defaults and
	// protocol tuning are configured exactly as dubbo-go documents them.
	//
	// The file is the single owner of the identity: the starter mirrors no
	// application name of its own, and application.name must be declared.
	// dubbo-go would otherwise default it to "dubbo.io", an identity the
	// application never declared.
	//
	// Protocols in the file tune the server whose ${spring.dubbo.server.<name>}
	// entry names the same kind; the entry supplies the endpoint (addr) and the
	// protocol id.
	ConfigFile string `value:"${config-file}" expr:"$ != ''"`
}

// ServerConfig is one dubbo server's listen settings, bound from
// ${spring.dubbo.server.<name>}. Addr and Protocol are both required: the
// starter assumes neither an endpoint nor a wire protocol on the
// application's behalf.
type ServerConfig struct {
	Addr     string `value:"${addr}" expr:"$ != ''"`
	Protocol string `value:"${protocol}" expr:"$ != ''"`
}

// Validate is the conf.Validator hook: Addr must be a host:port with a port in
// 1..65535, so a malformed address fails at binding rather than at server
// construction.
func (c ServerConfig) Validate() error {
	_, _, err := splitServerAddr(c.Addr)
	return err
}

// splitServerAddr parses a host:port listen address.
func splitServerAddr(addr string) (string, int, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, errutil.Explain(err, "dubbo: addr %q: want host:port", addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, errutil.Explain(nil, "dubbo: addr %q: port must be 1..65535", addr)
	}
	return host, port, nil
}

// configFile is the parsed native dubbogo.yaml: the koanf tree of the whole
// file, from which the instance takes its dubbo: block and each server takes
// its protocol and provider config. The path is kept so every error names the
// file it came from.
type configFile struct {
	path string
	tree *koanf.Koanf
}

// loadConfigFile reads and parses the native dubbogo.yaml at path. It is the
// single parse path: the instance's option and each server's protocol/provider
// config all come from the same tree.
func loadConfigFile(path string) (*configFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: read global config %s", path)
	}
	tree := koanf.New(".")
	if err := tree.Load(rawbytes.Provider(b), yaml.Parser()); err != nil {
		return nil, errutil.Explain(err, "dubbo: parse global config %s", path)
	}
	return &configFile{path: path, tree: tree}, nil
}

// validate enforces the file contract. It must run before dubbo.NewInstance:
// dubbo-go's init overwrites an omitted application.name with "dubbo.io", after
// which "not declared" is no longer visible. The decode into a throwaway value
// is also the only place a malformed file can surface an error — the
// InstanceOption applied inside NewInstance cannot return one.
func (f *configFile) validate() error {
	var probe dubbo.InstanceOptions
	if err := f.decode(&probe); err != nil {
		return err
	}
	if probe.Application == nil || probe.Application.Name == "" {
		return errutil.Explain(nil, "dubbo: config file %s must declare application.name", f.path)
	}
	return nil
}

// decode unmarshals the file's dubbo: block into o. Whatever is already in o is
// left alone, which is the point: dubbo-go seeds the options with its defaults
// before applying them, and the file must only override what it declares.
func (f *configFile) decode(o *dubbo.InstanceOptions) error {
	if err := f.tree.UnmarshalWithConf("dubbo", o, koanf.UnmarshalConf{Tag: "yaml"}); err != nil {
		return errutil.Explain(err, "dubbo: parse global config %s", f.path)
	}
	return nil
}
