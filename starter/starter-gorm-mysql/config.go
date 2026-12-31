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

package StarterGormMySQL

import (
	"net/url"
	"strings"
	"time"

	"go-spring.org/cloud/security"
	gormcore "go-spring.org/starter-gorm"
	"go-spring.org/stdlib/errutil"
)

// Config holds the configuration parameters for a MySQL connection. The shared
// pool/discovery/observe settings come from the embedded gormcore.Common; the
// fields below are the MySQL-specific connection parameters.
type Config struct {
	gormcore.Common

	// Driver names the [Driver] bean that assembles this instance's *gorm.DB,
	// selected by bean name. Empty means the single Driver bean in the
	// container (the bundled [DefaultDriver] unless the application contributes
	// its own); naming a bean that does not exist fails construction.
	Driver string `value:"${driver:=}"`

	User         string        `value:"${user}" expr:"$ != ''"` // Database username
	Password     string        `value:"${password}"`            // Database password
	Network      string        `value:"${net:=}"`               // Network type (tcp, unix), optional
	Addr         string        `value:"${addr:=}"`              // Database host:port or socket path (required unless ServiceName is set)
	DB           string        `value:"${db}" expr:"$ != ''"`   // Database name
	Timeout      time.Duration `value:"${timeout:=}"`           // Connection timeout
	ReadTimeout  time.Duration `value:"${read-timeout:=}"`      // Read timeout
	WriteTimeout time.Duration `value:"${write-timeout:=}"`     // Write timeout
	Charset      string        `value:"${charset:=}"`           // Character set, e.g., utf8mb4
	ParseTime    bool          `value:"${parse-time:=}"`        // Parse time values into time.Time
	Location     string        `value:"${loc:=}"`               // Timezone location, e.g., Asia/Shanghai

	// TLS configuration. When TLS.Enabled is set, the connection negotiates TLS
	// and a *tls.Config built from CA/cert/key/server-name/insecure-skip-verify
	// is registered with the mysql driver, then referenced in the DSN as
	// tls=<unique-name>. Uses the shared security.TLSConfig block, so keys
	// are nested (spring.gorm.<name>.tls.enabled, ...tls.cert-file, ...).
	TLS security.TLSConfig `value:"${tls}"`

	// tlsParam carries the resolved MySQL DSN "tls" value (built-in mode name or
	// a registered custom config name). It is set internally, not bound from
	// configuration.
	tlsParam string
}

// DSN constructs the MySQL Data Source Name based on the configuration.
func (c Config) DSN() string {
	var sb strings.Builder
	sb.WriteString(c.User)
	sb.WriteString(":")
	sb.WriteString(c.Password)
	sb.WriteString("@")

	network := c.Network
	if network == "" {
		network = "tcp"
	}

	sb.WriteString(network)
	sb.WriteString("(")
	sb.WriteString(c.Addr)
	sb.WriteString(")")
	sb.WriteString("/")
	sb.WriteString(url.PathEscape(c.DB))
	sb.WriteString("?")

	if c.Charset != "" {
		sb.WriteString("charset=")
		sb.WriteString(c.Charset)
		sb.WriteString("&")
	}

	if c.ParseTime {
		sb.WriteString("parseTime=true&")
	}

	if c.Location != "" {
		sb.WriteString("loc=")
		sb.WriteString(url.QueryEscape(c.Location))
		sb.WriteString("&")
	}

	if c.Timeout != 0 {
		sb.WriteString("timeout=")
		sb.WriteString(c.Timeout.String())
		sb.WriteString("&")
	}

	if c.ReadTimeout != 0 {
		sb.WriteString("readTimeout=")
		sb.WriteString(c.ReadTimeout.String())
		sb.WriteString("&")
	}

	if c.WriteTimeout != 0 {
		sb.WriteString("writeTimeout=")
		sb.WriteString(c.WriteTimeout.String())
		sb.WriteString("&")
	}

	if c.tlsParam != "" {
		sb.WriteString("tls=")
		sb.WriteString(c.tlsParam)
		sb.WriteString("&")
	}

	s := sb.String()
	return s[:len(s)-1]
}

// Validate is the conf.Validator hook: an entry needs a fixed addr or a
// service-name to resolve through discovery.
func (c Config) Validate() error {
	if c.Addr == "" && c.ServiceName == "" {
		return errutil.Explain(nil, "gorm mysql: one of addr or service-name must be set")
	}
	return nil
}
