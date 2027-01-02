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

package StarterGormSQLServer

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"go-spring.org/cloud/security"
	gormcore "go-spring.org/starter-gorm"
	"go-spring.org/stdlib/errutil"
)

// Config holds the configuration parameters for a SQL Server connection. The
// shared pool/discovery/observe settings come from the embedded gormcore.Common;
// the fields below are the SQL Server-specific connection parameters.
type Config struct {
	gormcore.Common

	// Driver names the [Driver] bean that assembles this instance's *gorm.DB,
	// selected by bean name. Empty means the single Driver bean in the
	// container (the bundled [DefaultDriver] unless the application contributes
	// its own); naming a bean that does not exist fails construction.
	Driver string `value:"${driver:=}"`

	User     string `value:"${user}" expr:"$ != ''"` // Database username
	Password string `value:"${password}"`            // Database password
	Host     string `value:"${host:=}"`              // Database host (required unless ServiceName is set)
	Port     string `value:"${port:=1433}"`          // Database port
	DB       string `value:"${db}" expr:"$ != ''"`   // Database name

	// Connect/dial timeouts. SQL Server has no DSN-level read/write timeout;
	// per-operation deadlines are driven through context. A zero value leaves
	// the driver default in place. The DSN parameters take whole seconds, so
	// sub-second durations round up to 1s rather than truncating to 0 (= no
	// timeout). A negative value is rejected at bind time.
	DialTimeout    time.Duration `value:"${dial-timeout:=}" expr:"int($) >= 0"`    // TCP dial timeout
	ConnectTimeout time.Duration `value:"${connect-timeout:=}" expr:"int($) >= 0"` // Login/connection timeout

	// TLS is the shared security.TLSConfig block. The keys the SQL Server DSN
	// can express map onto DSN parameters: tls.enabled → "encrypt=true",
	// tls.insecure-skip-verify → "TrustServerCertificate=true", tls.ca-file →
	// "certificate", tls.server-name → "hostNameInCertificate". mTLS
	// (cert-file/key-file) has no DSN slot here, so Validate rejects it at bind
	// time instead of silently ignoring it; use a custom connector for mTLS.
	TLS security.TLSConfig `value:"${tls}"`
}

// DSN constructs the SQL Server Data Source Name based on the configuration.
// Format: sqlserver://<user>:<password>@<host>:<port>?database=<db>&...
func (c Config) DSN() string {
	var sb strings.Builder
	sb.WriteString("sqlserver://")
	sb.WriteString(url.UserPassword(c.User, c.Password).String())
	sb.WriteString("@")
	sb.WriteString(c.Host)
	sb.WriteString(":")
	sb.WriteString(c.Port)
	sb.WriteString("?database=")
	sb.WriteString(url.QueryEscape(c.DB))

	if c.DialTimeout > 0 {
		sb.WriteString("&dial+timeout=")
		sb.WriteString(strconv.Itoa(ceilSeconds(c.DialTimeout)))
	}
	if c.ConnectTimeout > 0 {
		sb.WriteString("&connection+timeout=")
		sb.WriteString(strconv.Itoa(ceilSeconds(c.ConnectTimeout)))
	}
	if c.TLS.Enabled {
		sb.WriteString("&encrypt=true")
		if c.TLS.InsecureSkipVerify {
			sb.WriteString("&TrustServerCertificate=true")
		}
		if c.TLS.CAFile != "" {
			sb.WriteString("&certificate=")
			sb.WriteString(url.QueryEscape(c.TLS.CAFile))
		}
		if c.TLS.ServerName != "" {
			sb.WriteString("&hostNameInCertificate=")
			sb.WriteString(url.QueryEscape(c.TLS.ServerName))
		}
	}
	return sb.String()
}

// ceilSeconds rounds a positive duration up to whole seconds. The DSN timeout
// parameters accept integers only; truncating would turn a sub-second timeout
// into 0, which the driver reads as "no timeout".
func ceilSeconds(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int((d + time.Second - 1) / time.Second)
}

// Validate is the conf.Validator hook: an entry needs a fixed host or a
// service-name to resolve through discovery.
func (c Config) Validate() error {
	if c.Host == "" && c.ServiceName == "" {
		return errutil.Explain(nil, "gorm sqlserver: one of host or service-name must be set")
	}
	if c.TLS.CertFile != "" || c.TLS.KeyFile != "" {
		return errutil.Explain(nil, "gorm sqlserver: tls.cert-file/tls.key-file cannot be expressed in the sqlserver DSN; use a custom connector for mTLS")
	}
	return nil
}
