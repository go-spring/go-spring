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
 */package StarterGoZeroREST

import (
	"net"
	"strconv"

	"go-spring.org/stdlib/errutil"
)

// Config is the go-zero rest.Server's listen settings, bound from
// ${spring.go-zero.rest.server}. Addr must be explicitly configured; the
// server does not start without it.
type Config struct {
	Addr string `value:"${addr}" expr:"$ != ''"`
	Name string `value:"${name:=go-zero}"`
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
