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
	"strconv"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	"dubbo.apache.org/dubbo-go/v3/protocol"
	"go-spring.org/stdlib/errutil"
)

// Config is one dubbo server instance's listen and identity settings, bound
// from ${spring.dubbo.<name>}. Addr must be explicitly configured; the
// instance does not exist without it. Everything else dubbo-go can tune
// (registries, metrics, tracing, shutdown, filters) is a dubbo.InstanceOption
// the application's [Driver] appends when it assembles the instance.
type Config struct {
	// Driver names the [Driver] bean that assembles this instance, selected by bean
	// name. Empty means the single Driver bean in the container — fine while the
	// bundled [DefaultDriver] is the only one, an error once the application
	// contributes its own (then name the one to use). Naming a bean that does not
	// exist fails construction.
	Driver string `value:"${driver:=}"`

	Addr     string `value:"${addr}" expr:"$ != ''"`
	Name     string `value:"${name:=go-spring}"`
	Protocol string `value:"${protocol:=tri}"`
}

// InstanceOptions maps the bound Config onto the dubbo-go InstanceOption
// values that name the instance and bind its one protocol to Addr. It is how
// a Driver that REPLACES the standard assembly still honors the entry's
// config: append the application's registry, metrics, tracing and shutdown
// options after these. A zero Protocol means the documented default, so a
// Config literal without the tag machinery behaves like a bound one.
func (c Config) InstanceOptions() ([]dubbo.InstanceOption, error) {
	host, portStr, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return nil, errutil.Explain(err, "dubbo: addr %q", c.Addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, errutil.Explain(nil, "dubbo: addr %q: port must be 1..65535", c.Addr)
	}
	if c.Protocol == "" {
		c.Protocol = "tri"
	}
	return []dubbo.InstanceOption{
		dubbo.WithName(c.Name),
		dubbo.WithProtocol(
			protocol.WithID(c.Protocol),
			protocol.WithProtocol(c.Protocol),
			protocol.WithIp(host),
			protocol.WithPort(port),
		),
	}, nil
}
