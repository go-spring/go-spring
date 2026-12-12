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

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/global"
	"github.com/knadh/koanf"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/rawbytes"
	"go-spring.org/stdlib/errutil"
)

// GlobalConfig is the process-level dubbo instance, bound from
// ${spring.dubbo.global}. One instance serves every server in the process: it
// carries the dubbo application identity and the global capabilities
// (registries, metrics, tracing, TLS, shutdown) that dubbo-go clones into each
// server it creates.
//
// Every field must have a default: the whole block is optional, so a process
// that only configures servers still binds a zero GlobalConfig.
type GlobalConfig struct {
	// Name is the dubbo application name. It is the identity dubbo-go
	// registers and the name its internal services carry.
	Name string `value:"${name:=go-spring}"`

	// ConfigFile names a native dubbogo.yaml. Its dubbo: block is unmarshaled
	// straight into dubbo-go's InstanceOptions — no field-by-field translation —
	// so registries, config center, metadata report, metrics, otel, TLS,
	// shutdown, logger, provider/consumer defaults and protocol tuning are
	// configured exactly as dubbo-go documents them. It is layered over Name,
	// so a name in the file wins.
	//
	// Protocols in the file tune the server whose ${spring.dubbo.server.<name>}
	// entry names the same kind; the entry supplies the endpoint (addr) and the
	// protocol id.
	ConfigFile string `value:"${config-file:=}"`
}

// InstanceOptions maps the bound GlobalConfig onto the dubbo-go InstanceOption
// values the starter applies. A zero Name means the documented default, so a
// GlobalConfig literal behaves like a bound one.
func (c GlobalConfig) InstanceOptions() ([]dubbo.InstanceOption, error) {
	if c.Name == "" {
		c.Name = "go-spring"
	}
	opts := []dubbo.InstanceOption{dubbo.WithName(c.Name)}
	if c.ConfigFile != "" {
		opt, err := nativeConfigOption(c.ConfigFile)
		if err != nil {
			return nil, err
		}
		opts = append(opts, opt)
	}
	return opts, nil
}

// loadNative parses the native dubbogo.yaml at path into a fresh
// InstanceOptions. It is the single parse path: the instance uses the option
// built from the same koanf tree, and each server reads its protocol config
// from the parsed Protocols.
func loadNative(path string) (*koanf.Koanf, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: read global config %s", path)
	}
	k := koanf.New(".")
	if err := k.Load(rawbytes.Provider(b), yaml.Parser()); err != nil {
		return nil, errutil.Explain(err, "dubbo: parse global config %s", path)
	}
	return k, nil
}

// nativeConfigOption layers the file over the defaults already in dubbo-go's
// InstanceOptions. It is validated at construction, because the InstanceOption
// closure cannot return an error.
func nativeConfigOption(path string) (dubbo.InstanceOption, error) {
	k, err := loadNative(path)
	if err != nil {
		return nil, err
	}
	var probe dubbo.InstanceOptions
	if err := k.UnmarshalWithConf("dubbo", &probe, koanf.UnmarshalConf{Tag: "yaml"}); err != nil {
		return nil, errutil.Explain(err, "dubbo: parse global config %s", path)
	}
	return func(o *dubbo.InstanceOptions) {
		_ = k.UnmarshalWithConf("dubbo", o, koanf.UnmarshalConf{Tag: "yaml"})
	}, nil
}

// nativeProtocols returns the file's protocols: block. Each server picks the
// entry matching its kind; the starter has already validated the file through
// nativeConfigOption, so a parse failure here is impossible.
func nativeProtocols(path string) (map[string]*global.ProtocolConfig, error) {
	k, err := loadNative(path)
	if err != nil {
		return nil, err
	}
	var opts dubbo.InstanceOptions
	if err := k.UnmarshalWithConf("dubbo", &opts, koanf.UnmarshalConf{Tag: "yaml"}); err != nil {
		return nil, errutil.Explain(err, "dubbo: parse global config %s", path)
	}
	return opts.Protocols, nil
}

// ServerConfig is one dubbo server's listen settings, bound from
// ${spring.dubbo.server.<name>}. Addr must be explicitly configured; the
// server does not exist without it.
type ServerConfig struct {
	Addr     string `value:"${addr}" expr:"$ != ''"`
	Protocol string `value:"${protocol:=tri}"`

	// RegisterFunc names the [RegisterFunc] bean that registers this server's
	// services. Empty means the single RegisterFunc bean in the container —
	// fine while it is the only one, an error once the application
	// contributes several (then name the one to use). Naming a bean that does
	// not exist fails construction. One bean may serve several servers when
	// its function dispatches on the name it is handed.
	RegisterFunc string `value:"${register-func:=}"`
}
