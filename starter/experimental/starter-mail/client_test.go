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
	"context"
	"errors"
	"testing"

	"github.com/wneessen/go-mail"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/capability/source"
	admissionplane "go-spring.org/cloud/governance/controlplane/admission"
	loadbalanceplane "go-spring.org/cloud/governance/controlplane/loadbalance"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/loadbalance"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

// fakeMailer is a scripted tail: it records the batches it was handed. It
// stands in for the raw adapter so chain tests need no SMTP server.
type fakeMailer struct {
	batches  [][]*Message
	released bool
}

func (f *fakeMailer) Send(_ context.Context, msgs ...*Message) error {
	f.batches = append(f.batches, msgs)
	return nil
}

func (f *fakeMailer) Release(releaseRaw bool) error {
	if releaseRaw {
		f.released = true
	}
	return nil
}

// bccLayer wraps the head it found and adds a fixed Bcc to every message — the
// kind of behavior change no SMTP hook could express.
type bccLayer struct {
	InnerMailer
	bcc string
}

func (b bccLayer) Send(ctx context.Context, msgs ...*Message) error {
	for _, m := range msgs {
		m.Bcc = append(m.Bcc, b.bcc)
	}
	return b.InnerMailer.Send(ctx, msgs...)
}

// newChainMailer builds a Mailer whose chain bottoms out in tail — identity
// and governance layers real (executor from an unarmed manager, governance off).
func newChainMailer(t *testing.T, tail InnerMailer) *Mailer {
	t.Helper()
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	fact2, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	res, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	adm, err := admission.NewManager(fact2)
	if err != nil {
		t.Fatal(err)
	}
	ctr := &governance.Runtime{
		Resilience:  res,
		LoadBalance: mustLbManager(t),
		Admission:   adm,
		ClientFault: clientfault.NewManager(),
		ServerFault: serverfault.NewManager(),
		Directory:   discovery.NewManager(nil),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
	}
	if _, err := loadbalanceplane.NewCenter(context.Background(), ctr.LoadBalance, source.NewPushSource(loadbalance.Settings{})); err != nil {
		t.Fatal(err)
	}
	if _, err := admissionplane.NewCenter(context.Background(), ctr.Admission, source.NewPushSource(admission.Settings{})); err != nil {
		t.Fatal(err)
	}
	raw := NewRawMailer(nil, "")
	guard := NewGuardMailer(raw, "hot", "", resilience.TimeoutRetry{}, ctr)
	return &Mailer{chain: NewObsMailer(&GuardMailer{exec: guard.exec, next: tail, prop: guard.prop})}
}

// TestNormalSendErrorIsPermanentAnswer pins the classification the guard hands
// the resilience seam: only a malformed message or a definite server rejection
// is normal; a connection failure is not, even though go-mail reports it as
// non-temporary.
func TestNormalSendErrorIsPermanentAnswer(t *testing.T) {
	malformed := &mail.SendError{Reason: mail.ErrNoUnencoded}
	assert.That(t, isNormalSendError(malformed)).True()
	assert.That(t, isNormalSendError(errors.Join(errors.New("send failed"), malformed))).True()

	// No server verdict: these are downstream faults.
	assert.That(t, isNormalSendError(&mail.SendError{Reason: mail.ErrConnCheck})).False()
	assert.That(t, isNormalSendError(&mail.SendError{Reason: mail.ErrWriteContent})).False()
	assert.That(t, isNormalSendError(errors.New("connection refused"))).False()
	assert.That(t, isNormalSendError(nil)).False()
}

// TestMailerWrapperRewritesMessages pins the wrap-head protocol: a custom layer
// over the chain head rewrites the batch, and Send runs through it.
func TestMailerWrapperRewritesMessages(t *testing.T) {
	fake := &fakeMailer{}
	m := newChainMailer(t, fake)
	m.SetMailerWrapper(func(head InnerMailer) InnerMailer {
		return bccLayer{InnerMailer: head, bcc: "audit@example.com"}
	})

	msg := &Message{From: "a@example.com", To: []string{"b@example.com"}, Subject: "s"}
	assert.Error(t, m.Send(context.Background(), msg)).Nil()

	got := fake.batches[0][0]
	assert.That(t, len(got.Bcc)).Equal(1)
	assert.That(t, got.Bcc[0]).Equal("audit@example.com")
}

// TestChainRelease pins the teardown: Close is the head's Release(true) and
// reaches the tail through the layers.
func TestChainRelease(t *testing.T) {
	fake := &fakeMailer{}
	m := newChainMailer(t, fake)
	assert.Error(t, m.Close()).Nil()
	assert.That(t, fake.released).True()
}

// mustLbManager builds the load-balancing authority the test's runtime needs.
func mustLbManager(t *testing.T) *loadbalance.Manager {
	t.Helper()
	obs, err := loadbalance.NewOTelObserver()
	if err != nil {
		t.Fatal(err)
	}
	return loadbalance.NewManager(loadbalance.NewFactory([]loadbalance.Provider{loadbalance.NewBuiltinProvider()}), obs, loadbalance.ManagerConfig{})
}
