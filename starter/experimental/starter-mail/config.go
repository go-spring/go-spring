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

package StarterMail

import (
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
)

// Config defines an SMTP mailer's connection and authentication settings.
type Config struct {
	// Host is the SMTP server hostname, e.g., "smtp.examples/basic/wiring_test.go.com". It is
	// required; there is no localhost fallback (fail-fast at startup).
	Host string `value:"${host}" expr:"$ != ''"`

	// Port is the SMTP server port. 587 (submission + STARTTLS) is the default;
	// use 465 with tls.mode=tls for implicit TLS, or 25/1025 for plaintext.
	Port int `value:"${port:=587}"`

	// Username is the SMTP auth username. When empty, no authentication is
	// performed and the mailer connects anonymously.
	Username string `value:"${username:=}"`

	// Password is the SMTP auth password, used together with Username.
	Password string `value:"${password:=}"`

	// AuthType selects the SMTP authentication mechanism. It is only consulted
	// when Username is set. One of: "auto" (negotiate the strongest mechanism
	// the server offers), "plain", "login", "cram-md5". Default is "auto".
	AuthType string `value:"${auth-type:=auto}" expr:"$ == '' || lower($) in ['auto', 'plain', 'login', 'cram-md5', 'crammd5']"`

	// From is the default sender address used when a Message does not set its
	// own From. It may be empty, in which case every Message must set From.
	From string `value:"${from:=}"`

	// TLS configures transport security for the connection.
	TLS TLSConfig `value:"${tls}"`

	// Ping enables the startup connectivity probe: when true the constructor
	// dials the SMTP server once and fails startup if it is unreachable,
	// surfacing misconfiguration early. Default is false: a server that is not
	// up yet must not block the application from starting; connectivity problems
	// surface on first use instead. Set true to restore fail-fast behaviour.
	Ping bool `value:"${ping:=false}"`

	// PingTimeout bounds the startup probe run by Ping. The 1500ms default
	// covers what ONE probe pays - dial, TLS handshake, auth and a trivial
	// request - so raise it only for a genuinely slow handshake; a server that
	// is not up yet is a reason to leave Ping off, not a longer wait.
	PingTimeout time.Duration `value:"${ping-timeout:=1500ms}" expr:"int($) > 0"`

	// The embedded [resilience.TimeoutRetry] is this instance's STATIC
	// timeout/retry baseline, seeded into the governance channel at
	// construction: the policy a call runs under when the pushed document
	// names no rule for this label — a pushed rule always wins, so this is
	// the "set a sensible default in config, adjust urgently through
	// governance" split. A leg left unset adopts the family's conservative
	// floor for it, field-wise (see [resilience.Conservative]) — no budget
	// leg ever stays open. Keys: timeout, connect-timeout, retry.* — the
	// same shape [discovery.Addressing] uses for its shared block.
	resilience.TimeoutRetry
}

// TLSConfig configures transport security for the SMTP connection. Mode selects
// how encryption is negotiated; the remaining fields refine certificate
// verification.
type TLSConfig struct {
	// Mode selects the transport security policy:
	//   - "starttls" (default): connect in plaintext then upgrade via STARTTLS,
	//     required (the connection fails if the server does not offer it).
	//   - "tls": implicit TLS from the first byte (SMTPS, typically port 465).
	//   - "none": no encryption; intended for local test servers only.
	Mode string `value:"${mode:=starttls}" expr:"lower($) in ['starttls', 'tls', 'none']"`

	// InsecureSkipVerify disables server certificate verification. It is
	// intended for testing only and must not be used in production.
	InsecureSkipVerify bool `value:"${insecure-skip-verify:=false}"`
}
