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

package StarterGoZero

import (
	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/service"
	"go-spring.org/stdlib/errutil"
)

// Config holds the shared process-wide go-zero ServiceConf source, bound from
// ${spring.go-zero}. When both rest and zrpc run in the same process, setting
// this gives process-wide settings (Log, Mode, Telemetry, DevServer, Shutdown,
// Profiling) a single owner instead of duplicating them in both protocol files.
type Config struct {
	// ConfigFile names a native go-zero ServiceConf file (.yaml, .yml, .json,
	// .json5 or .toml) loaded with go-zero's own conf.Load.
	ConfigFile string `value:"${config-file}" expr:"$ != ''"`
}

// NewServiceConf loads the shared process-wide service.ServiceConf from c.
func NewServiceConf(c Config) (*service.ServiceConf, error) {
	var sc service.ServiceConf
	if err := conf.Load(c.ConfigFile, &sc); err != nil {
		return nil, errutil.Explain(err, "go-zero: load shared service config %s", c.ConfigFile)
	}
	return &sc, nil
}

// ApplyServiceConf overlays the shared process-wide ServiceConf onto dst while
// preserving dst.Name so each protocol server keeps its own name in logs and
// metrics.
func ApplyServiceConf(dst, shared *service.ServiceConf) {
	if shared == nil {
		return
	}
	name := dst.Name
	*dst = *shared
	if name != "" {
		dst.Name = name
	}
}
