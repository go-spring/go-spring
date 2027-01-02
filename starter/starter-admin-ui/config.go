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

package StarterAdminUI

import (
	"net/url"
	"strings"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// Config carries the settings bound from the "spring.admin-ui.*" property tree.
// It is bound via gs.TagArg("${spring.admin-ui}") on NewServer and held by
// Server as unexported state. There is no enabled switch: configuring
// spring.admin-ui.addr is what activates the starter, and removing it turns
// the server off.
type Config struct {
	// Addr is the listen address for the Admin UI HTTP server. There is no
	// default: setting this key is what activates the starter (matching
	// starter-actuator's spring.actuator.addr contract). Documented layout:
	// main HTTP server (:9090), actuator (:9370), admin UI (:9280), pprof
	// (127.0.0.1:9981), so all four can coexist in a single process.
	Addr string `value:"${addr}" expr:"$ != ''"`

	// TLS is the shared security block, applied to both sides: when enabled
	// the dashboard listener serves HTTPS (cert-file/key-file required), and
	// outbound polling uses ca-file/server-name/insecure-skip-verify to verify
	// https instances (plus cert-file/key-file as a client certificate when
	// set).
	TLS security.TLSConfig `value:"${tls}"`

	// Token, when set, requires each request to present it as an
	// "Authorization: Bearer <token>" header. Takes precedence over
	// Username/Password. The dashboard aggregates operational detail (build
	// revisions, component errors), so on a non-loopback Addr it should be
	// protected by Token or Username+Password — otherwise startup logs a
	// warning.
	Token string `value:"${token:=}"`

	// Username and Password, when both set, require HTTP Basic authentication
	// on incoming dashboard requests.
	Username string `value:"${username:=}"`
	Password string `value:"${password:=}"`

	// PollToken, when set, is sent as "Authorization: Bearer <token>" on every
	// poll request to the configured actuator instances. Takes precedence over
	// PollUsername/PollPassword. Matches starter-actuator's spring.actuator.token.
	PollToken string `value:"${poll-token:=}"`

	// PollUsername and PollPassword, when both set, are sent as HTTP Basic
	// credentials on every poll request to the configured actuator instances.
	PollUsername string `value:"${poll-username:=}"`
	PollPassword string `value:"${poll-password:=}"`

	// Instances is the list of actuator base URLs the UI polls, e.g.
	// "http://10.0.0.1:9370". Empty is intentionally allowed: an operator may
	// configure instances later without redeploying, and the UI degrades to a
	// "no instances configured" state rather than failing to start.
	Instances []string `value:"${instances:=}"`

	// Interval is how often the background poller refreshes the snapshot. A
	// short default keeps the dashboard usefully live while staying cheap: with
	// N instances and 5 endpoints each the load is 5N/Interval requests/sec.
	Interval time.Duration `value:"${interval:=10s}" expr:"int($) > 0"`

	// Timeout bounds a single HTTP call to one endpoint on one instance. The 5
	// endpoints per instance are polled concurrently, so a slow or wedged
	// instance adds at most roughly one Timeout to a sweep.
	Timeout time.Duration `value:"${timeout:=3s}" expr:"int($) > 0"`

	// Title is rendered in the page <title> and header. Configurable so the
	// same binary shipped to multiple environments can label the dashboard
	// with the environment name ("prod cluster", "staging", ...).
	Title string `value:"${title:=Go-Spring Admin}"`
}

// Validate enforces cross-field and slice-element invariants that field-level
// expr tags cannot express: Basic auth pairs must be configured together, and
// every instance entry must be a plain http/https URL without embedded
// credentials (so passwords are never rendered into the dashboard or JSON API).
func (c Config) Validate() error {
	if (c.Username == "") != (c.Password == "") {
		return errutil.Explain(nil, "admin-ui: username and password must be set together")
	}
	if (c.PollUsername == "") != (c.PollPassword == "") {
		return errutil.Explain(nil, "admin-ui: poll-username and poll-password must be set together")
	}
	for i, raw := range c.Instances {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errutil.Explain(netutil.RedactURLInError(err, raw), "admin-ui: instances[%d] (%q) must be an http or https URL with a host", i, netutil.RedactURL(raw))
		}
		if u.User != nil {
			return errutil.Explain(nil, "admin-ui: instances[%d] must not embed credentials in URL; use poll-token or poll-username/poll-password", i)
		}
	}
	return nil
}
