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

// client.go is the "resource entity" concept of this starter: the Mailer
// wrapper mail beans are injected as, hollowed into an InnerMailer chain — the
// governance layer builds each send's identity and runs it under the resilience
// executor, the adapter layer builds and delivers the messages. A send's
// identity is [operation], also here — a declaration only; the signals are
// emitted by the resilience layer. Its vocabulary is its own: email is not
// messaging (there is no broker, no destination, no consumer side), so the
// labels are email.* rather than messaging.*. The result axis (status) is the
// ecosystem-wide one, so a mail failure still joins the same query shape as
// every other client.

package StarterMail

import (
	"bytes"
	"context"
	"errors"

	"github.com/wneessen/go-mail"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
	"go.opentelemetry.io/otel/attribute"
)

// Attachment is a file attached to a Message. Filename is the name shown to the
// recipient; Data holds the raw file bytes. The mailer does not read from disk —
// the caller renders or loads the content and passes the bytes in.
type Attachment struct {
	Filename string
	Data     []byte
}

// Message describes one outbound email. A plain-text body, an HTML body, or both
// (sent as a multipart/alternative) may be supplied; the recipient's client
// picks the richest part it can render. The starter intentionally ships no
// template engine — the caller renders HTML itself and passes the final string.
type Message struct {
	// From overrides the mailer's default sender for this message. When empty
	// the mailer's configured From is used; if both are empty, Send fails.
	From string

	// To, Cc, and Bcc are recipient address lists. At least one To is required.
	To  []string
	Cc  []string
	Bcc []string

	// Subject is the email subject line.
	Subject string

	// Text is the plain-text body. HTML is the HTML body. When both are set the
	// message is multipart/alternative; when only one is set that is the body.
	Text string
	HTML string

	// Attachments are files attached to the message.
	Attachments []Attachment
}

// Mailer wraps an SMTP client configured for one server. It is safe to hold as a
// bean: each Send dials the server, delivers, and closes the connection, so no
// long-lived socket is kept between calls. It holds exactly two things: the
// private chain Send runs through (reorganized with [Mailer.SetMailerWrapper])
// and [Mailer.Client], the raw client as a read-only handle. [newMailer] is the
// only way to build one.
type Mailer struct {
	// chain is the chain Send runs through: identity over governance over the
	// raw adapter by default, so the default path is always declared and
	// protected. Reorganize it with [Mailer.SetMailerWrapper]; build-time only.
	chain InnerMailer

	// Client is the raw go-mail client — the original object, not a wrapper. A
	// read-only handle, never to send through: that would bypass the chain.
	Client *mail.Client

	// from is the default sender, fixed by [newMailer].
	from string
}

// SetMailerWrapper installs wrap over the mailer's chain from now on. wrap is
// handed the current head and must return a layer that delegates down to it — a
// layer that cuts the call off would bypass the executor.
//
// Build-time only: call it after the mailer bean is constructed and before the
// first send.
func (m *Mailer) SetMailerWrapper(wrap func(InnerMailer) InnerMailer) {
	m.chain = wrap(m.chain)
}

// Send delivers one or more messages. It opens a single connection, sends all of
// them, and closes it. An error is returned if any message is invalid or if the
// connection or delivery fails. Declared, governed and observed through the
// chain; see [InnerMailer].
func (m *Mailer) Send(ctx context.Context, msgs ...*Message) error {
	if len(msgs) == 0 {
		return nil
	}
	return m.chain.Send(ctx, msgs...)
}

// Close tears the mailer down through its chain — the head's Release(true):
// the executor goes, and with it nothing else, because the SMTP client holds no
// live resource (each Send dials and closes its own connection). It is the gs
// destroy method.
func (m *Mailer) Close() error { return m.chain.Release(true) }

// InnerMailer is the seam the mailer's internals are hollowed into: the send
// traffic SMTP carries. go-mail offers no hook or plugin point and delivers a
// concrete type, so this interface is the ONLY way to modify what happens under
// the promoted Send.
//
// The default chain is the identity layer over the governance layer over a raw
// adapter, and [Mailer.SetMailerWrapper] is where a custom layer goes: implement
// this interface (embed the head you are handed to inherit the methods you do
// not care about) and return your layer wrapping it. The chain under the layer keeps
// doing its job — the batch a layer rewrites is the batch the identity layer
// declares, and the executor still protects every send.
//
// Release follows the chain protocol: every layer takes away its OWN resources
// and passes the flag to the layer under it; [Mailer.Close] is the head's
// Release(true).
type InnerMailer interface {
	// Send delivers the message batch in one connection.
	Send(ctx context.Context, msgs ...*Message) error
	// Release releases the layer's own resources, then hands releaseRaw to
	// the layer under it.
	Release(releaseRaw bool) error
}

// RawMailer is the adapter layer at the tail: it builds every message and hands
// the batch to the client in one connection. The build/deliver logic lives here
// — the layers above it know nothing of MIME. [NewRawMailer] builds it.
type RawMailer struct {
	client *mail.Client
	from   string
}

// NewRawMailer wraps a raw client (with its default sender) as the chain's
// tail.
func NewRawMailer(client *mail.Client, from string) *RawMailer {
	return &RawMailer{client: client, from: from}
}

// Release closes the client's idle connection, if any — with releaseRaw only;
// the shallow release leaves it as-is. Each Send dials its own connection, so
// there is usually nothing live to release.
func (r *RawMailer) Release(releaseRaw bool) error {
	if !releaseRaw {
		return nil
	}
	return r.client.Close()
}

// Send builds every message, then hands the batch to the client in one
// connection.
func (r *RawMailer) Send(ctx context.Context, msgs ...*Message) error {
	built := make([]*mail.Msg, 0, len(msgs))
	for _, msg := range msgs {
		mm, err := r.build(msg)
		if err != nil {
			return err
		}
		built = append(built, mm)
	}
	if err := r.client.DialAndSendWithContext(ctx, built...); err != nil {
		return errutil.Explain(err, "mail: send failed")
	}
	return nil
}

// build converts a Message into a go-mail Msg, validating the sender and
// recipients and assembling the body and attachments.
func (r *RawMailer) build(msg *Message) (*mail.Msg, error) {
	from := msg.From
	if from == "" {
		from = r.from
	}
	if from == "" {
		return nil, errutil.Explain(nil, "mail: no From address (set message.From or spring.mail...from)")
	}
	if len(msg.To) == 0 {
		return nil, errutil.Explain(nil, "mail: message has no recipients (To)")
	}

	mm := mail.NewMsg()
	if err := mm.From(from); err != nil {
		return nil, errutil.Explain(err, "mail: invalid From address %q", from)
	}
	if err := mm.To(msg.To...); err != nil {
		return nil, errutil.Explain(err, "mail: invalid To address")
	}
	if len(msg.Cc) > 0 {
		if err := mm.Cc(msg.Cc...); err != nil {
			return nil, errutil.Explain(err, "mail: invalid Cc address")
		}
	}
	if len(msg.Bcc) > 0 {
		if err := mm.Bcc(msg.Bcc...); err != nil {
			return nil, errutil.Explain(err, "mail: invalid Bcc address")
		}
	}
	mm.Subject(msg.Subject)

	switch {
	case msg.HTML != "" && msg.Text != "":
		mm.SetBodyString(mail.TypeTextPlain, msg.Text)
		mm.AddAlternativeString(mail.TypeTextHTML, msg.HTML)
	case msg.HTML != "":
		mm.SetBodyString(mail.TypeTextHTML, msg.HTML)
	default:
		mm.SetBodyString(mail.TypeTextPlain, msg.Text)
	}

	for _, a := range msg.Attachments {
		if err := mm.AttachReader(a.Filename, bytes.NewReader(a.Data)); err != nil {
			return nil, errutil.Explain(err, "mail: failed to attach %q", a.Filename)
		}
	}
	return mm, nil
}

// GuardMailer is the governance layer: it runs every send under the resilience
// executor, which applies rate limiting, breaking and retrying — and emits the
// send's span, metrics and access log from the one point that sees the whole
// call, attempts included. [NewGuardMailer] builds it, executor included: the
// executor is the layer's own business end to end — built, used and closed
// inside it.
type GuardMailer struct {
	exec    chain.Executor
	service string // the governance label this layer guards, stamped onto each call
	next    InnerMailer
	prop    traffic.Propagator
}

// NewGuardMailer builds the governance layer over next, constructing its own
// executor: center carries the container's facilities (see [outbound.Runtime])
// and instanceName/host fix the governance label its limiter and breaker state
// scope by.
func NewGuardMailer(next InnerMailer, instanceName, host string, defaults resilience.TimeoutRetry, runtime *outbound.Runtime) *GuardMailer {
	label := label.ServiceLabel("mail", instanceName, host)
	return &GuardMailer{exec: runtime.ExecutorFor("mail", label, nil, defaults), service: label, next: next, prop: runtime.Traffic}
}

// Release hands releaseRaw to the layer under it, and on the FULL teardown
// takes down the executor — the layer's own resource.
func (g *GuardMailer) Release(releaseRaw bool) error {
	err := g.next.Release(releaseRaw)
	if releaseRaw && g.exec != nil {
		_ = g.exec.Close()
	}
	return err
}

// Send builds the batch's semantic identity ([operation]) and runs the batch
// under the executor with that one operation — passed explicitly, so the
// executor reads the whole description from its signature. Retry is never
// declared here: a send is a second side effect when repeated, so the governance
// document must simply not configure a retry schedule for this label. No RetryOn
// class is declared either — a transient SMTP failure is not retried by this
// adapter even when a schedule is present.
func (g *GuardMailer) Send(ctx context.Context, msgs ...*Message) error {
	op := operation(ctx, g.prop, msgs)
	// Name the service on the operation: the fault layer matches its rules on it
	// and sits outside this executor.
	op.Service = g.service
	_, err := chain.Run(ctx, g.exec, op, func(attemptCtx context.Context, _ chain.Peer) (struct{}, error) {
		return struct{}{}, g.next.Send(attemptCtx, msgs...)
	}, chain.AnswerIf(isNormalSendError))
	return err
}

// isNormalSendError reports whether a send error is the SMTP server's DEFINITE
// answer rather than evidence that it is unhealthy: the message was malformed
// before it was sent, or the server answered with a permanent (5xx) rejection.
// Those must neither trip the breaker nor trigger a retry. Transport failures
// (connection checks, writes), temporary 4xx replies and ambiguous errors stay
// downstream faults. The error is still returned to the caller verbatim.
//
// IsTemp() alone is not enough: go-mail computes it from the error text's first
// byte, so a connection error (not a numeric SMTP reply) is also "non-temporary".
// The reason is what separates "the server answered" from "we never got an
// answer".
func isNormalSendError(err error) bool {
	var se *mail.SendError
	if !errors.As(err, &se) {
		return false
	}
	switch se.Reason {
	case mail.ErrGetSender, mail.ErrGetRcpts, mail.ErrNoUnencoded:
		// The message could not be formed; no server verdict exists, and the
		// dependency is not at fault.
		return true
	case mail.ErrSMTPMailFrom, mail.ErrSMTPRcptTo, mail.ErrSMTPData,
		mail.ErrSMTPDataClose, mail.ErrSMTPReset:
		code := se.ErrorCode()
		return code >= 500 && code < 600
	default:
		// Connection check, content write, reset without a reply, ambiguous:
		// no definite answer from the server.
		return false
	}
}

// ObsMailer is the head layer: it hands the batch down. The identity the layer
// once declared on the context now travels as the explicit operation the
// governance layer under it builds and passes to [chain.Run], so there is
// nothing to declare here. [NewObsMailer] builds it.
type ObsMailer struct {
	next InnerMailer
}

// NewObsMailer builds the identity layer over next.
func NewObsMailer(next InnerMailer) *ObsMailer { return &ObsMailer{next: next} }

// Release hands releaseRaw to the layer under it — this layer holds no
// resource.
func (o *ObsMailer) Release(releaseRaw bool) error { return o.next.Release(releaseRaw) }

// Send hands the batch down.
func (o *ObsMailer) Send(ctx context.Context, msgs ...*Message) error {
	return o.next.Send(ctx, msgs...)
}

// emailSystem is the value the email.system label carries — the capability's
// name, not a per-instance choice.
const emailSystem = "smtp"

// accessTag is the static log tag for the mail access log. It is registered
// here, at package init, because a tag must exist before the framework's first
// property refresh — see [log.RegisterTag].
var accessTag = log.RegisterAppTag("mail", "access")

// operation is the semantic identity of one send batch.
//
// The batch's size rides in Detail rather than Attrs: it varies per call, so as
// a metric label it would multiply the series. Detail reaches the span and the
// log and never a label, which also levels a send's success log at Debug (a
// send carries a count, so it almost always carries detail).
//
// Retry is governance-only: this call declares none, and a resend is a second
// email, so the governance document must not configure a schedule for the label.
func operation(ctx context.Context, prop traffic.Propagator, msgs []*Message) chain.Operation {
	o := chain.NewOperation(ctx, prop)
	o.Request.System = emailSystem
	o.Request.Action = "mail.send"
	o.Observe = chain.Observe{
		Metric: chain.Metric{
			Name: "email.client",
			Attrs: []attribute.KeyValue{
				attribute.String("email.system", emailSystem),
				attribute.String("email.operation", "send"),
			},
		},
		Span: chain.Span{Attrs: []attribute.KeyValue{
			attribute.String("email.system", emailSystem),
			attribute.String("email.operation", "send"),
		}},
		Log: chain.Log{
			Tag: accessTag,
			Fields: []log.Field{
				log.String("email.system", emailSystem),
				log.String("email.operation", "send"),
			},
		},
	}
	if n := recipientCount(msgs); n > 0 {
		o.Observe.Span.Attrs = append(o.Observe.Span.Attrs, attribute.Int("email.recipients.count", n))
		o.Observe.Log.Fields = append(o.Observe.Log.Fields, log.Int("email.recipients.count", n))
		o.Observe.Log.QuietSuccess = true
	}
	return o
}

// sendDetail renders the per-call detail the span and the log carry. It is
// deliberately not what the mail says or whom it is addressed to: recipients
// and subject are personal data, and on a failure the access log is written at
// Warn unconditionally — so the addresses would be recorded precisely when the
// send is already going wrong. The batch's size is what a span or a log line
// needs to be useful, and it is bounded, so it stays a detail rather than a
// label. The addresses stay in the caller's own records, where the data's owner
// put them. Bcc is not counted separately — the confidential list is not this
// layer's to see.
func recipientCount(msgs []*Message) int {
	recipients := 0
	for _, m := range msgs {
		recipients += len(m.To) + len(m.Cc)
	}
	return recipients
}
