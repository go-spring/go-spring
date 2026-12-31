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

// Package StarterMail sends email over SMTP: one [Mailer] bean per entry under
// spring.mail.<name>, named after the entry. Blank-importing the package
// declares the "mail" component and binds [Config] for every entry.
//
// [Mailer.Send] delivers one or more [Message] values over a single connection
// opened for that call and closed afterwards, so the bean holds no long-lived
// socket. Every send runs through the governance chain built at construction,
// with the static timeout/retry baseline embedded in [Config] as its floor; a
// layer of your own goes in with [Mailer.SetMailerWrapper] before the first
// send, and [Mailer.Close] releases the chain. There is no template engine:
// the caller renders the HTML and passes the string.
//
// The server is described by `host` (required), `port` (default 587),
// `username`/`password` (empty means no authentication), `auth-type` and the
// `tls` block, whose `mode` is starttls, tls or none (see [TLSConfig]). The
// `from` key is the default sender; when it is empty every Message must set
// its own. `ping` (default false) dials the server once at startup and fails
// boot when it is unreachable.
package StarterMail

import (
	"context"
	"crypto/tls"
	"strings"

	"github.com/wneessen/go-mail"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("mail",
		starter.Kind("mail"),
		starter.Claims("${spring.mail}", ""),
		starter.Config[Config](),
	)
	// Register one SMTP mailer bean per entry under "${spring.mail}". The
	// prefix names the implementation, so there is no `backend` discriminator:
	// every entry is an instance. A gs.Module is used so
	// each instance's ctor can take the runtime alongside its config — the
	// *Mailer bean owns the resilience executor, which the ctor builds while
	// assembling the mailer and Destroy tears down — and to attach the
	// file:line of this registration to the bean for diagnostics. There is no
	// default singleton — select one by name (e.g. autowire:"notify").
	gs.Module(gs.OnProperty("spring.mail"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		return conf.BindEach(p, "${spring.mail}", func(name string, c Config) error {
			r.Provide(newMailer, gs.IndexArg(0, gs.ContextArg()),
				gs.IndexArg(1, gs.ValueArg(name)),
				gs.IndexArg(2, gs.ValueArg(c)),
				// The runtime is the family's sole injection point: it hands
				// out the resilience/fault/loadbalance authorities.
			).Name(name).Destroy((*Mailer).Close)
			return nil
		})
	})
}

// newMailer builds a Mailer from config. The container has already validated
// Host, AuthType and TLS.Mode through the Config expr tags; when Ping is
// enabled the constructor probes the server once at startup so a connectivity
// problem surfaces at boot rather than on the first send.
//
// runtime is the container-injected runtime — the family's sole injection
// point; the ctor hands it to the chain's governance layer, which builds its
// executor from it, so the mailer is assembled complete in one step.
// The resilience manager is required: the container supplies it via the
// runtime, so a runtime without one fails at construction.
func newMailer(ctx context.Context, name string, c Config, runtime *outbound.Runtime) (*Mailer, error) {
	log.Debug(ctx, log.TagAppDef, "creating mailer", func() []log.Field {
		return []log.Field{
			log.String("host", c.Host),
			log.Int("port", c.Port),
			log.String("auth", c.AuthType),
			log.String("tls", c.TLS.Mode),
			log.String("from", c.From),
		}
	})

	// No dial timeout here: go-mail's own DefaultTimeout (15s) is the
	// transport-side floor, and a governed send's ctx deadline overrides it,
	// so it only bounds a call every policy layer stayed silent on.
	opts := []mail.Option{
		mail.WithPort(c.Port),
	}

	if c.Username != "" {
		authType, err := parseAuthType(c.AuthType)
		if err != nil {
			return nil, err
		}
		opts = append(opts,
			mail.WithSMTPAuth(authType),
			mail.WithUsername(c.Username),
			mail.WithPassword(c.Password),
		)
	} else {
		opts = append(opts, mail.WithSMTPAuth(mail.SMTPAuthNoAuth))
	}

	// Config.TLS.Mode's expr restricts the value to starttls|tls|none; every
	// branch below is reachable through the container.
	switch strings.ToLower(c.TLS.Mode) {
	case "starttls":
		opts = append(opts, mail.WithTLSPolicy(mail.TLSMandatory))
	case "tls":
		opts = append(opts, mail.WithSSL())
	case "none":
		opts = append(opts, mail.WithTLSPolicy(mail.NoTLS))
	}
	if c.TLS.InsecureSkipVerify {
		opts = append(opts, mail.WithTLSConfig(&tls.Config{
			InsecureSkipVerify: true,
			ServerName:         c.Host,
		}))
	}

	client, err := mail.NewClient(c.Host, opts...)
	if err != nil {
		return nil, errutil.Explain(err, "mail: failed to create client for %s:%d", c.Host, c.Port)
	}

	// Ping (opt-in): dial the server once and close it so a bad host, port,
	// auth, or TLS setting is caught at startup instead of on the first send.
	if c.Ping {
		// The probe is a raw dial outside governance, so the deadline travels
		// in the ctx: this instance's own `ping-timeout`, not a number of our own.
		pctx, cancel := context.WithTimeout(ctx, c.PingTimeout)
		defer cancel()
		if err := client.DialWithContext(pctx); err != nil {
			return nil, errutil.Explain(err, "mail: startup dial to %s:%d failed", c.Host, c.Port)
		}
		if err := client.Close(); err != nil {
			return nil, errutil.Explain(err, "mail: closing startup probe connection failed")
		}
	}

	log.Info(ctx, log.TagAppDef, "create mailer success", log.String("host", c.Host), log.Int("port", c.Port))
	// The chain owns everything: governance over the raw adapter. Governance is
	// applied HERE, while the mailer is built, so the bean cannot exist
	// half-assembled; a caller that wires the chain by hand through
	// [NewGuardMailer] must supply a [outbound.Runtime] over a
	// [resilience.Manager], since the runtime is required to carry one —
	// [outbound.Runtime.ExecutorFor] panics otherwise, never a graceful
	// downgrade.
	raw := NewRawMailer(client, c.From)
	guard := NewGuardMailer(raw, name, c.Host, c.TimeoutRetry, runtime)
	return &Mailer{Client: client, from: c.From, chain: guard}, nil
}

// parseAuthType maps the config string onto a go-mail SMTP auth mechanism.
func parseAuthType(s string) (mail.SMTPAuthType, error) {
	switch strings.ToLower(s) {
	case "", "auto":
		return mail.SMTPAuthAutoDiscover, nil
	case "plain":
		return mail.SMTPAuthPlain, nil
	case "login":
		return mail.SMTPAuthLogin, nil
	case "cram-md5", "crammd5":
		return mail.SMTPAuthCramMD5, nil
	default:
		// Unreachable through the container: Config.AuthType's expr rejects
		// every other value. Kept so the mapping never silently falls back.
		return "", errutil.Explain(nil, "mail: unknown auth-type %q (want auto|plain|login|cram-md5)", s)
	}
}
