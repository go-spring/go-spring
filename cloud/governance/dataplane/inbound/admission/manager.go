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

package admission

import (
	"reflect"
	"sync"

	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/stdlib/errutil"
)

// Manager is the inbound configuration authority: it holds the pushed
// [Settings] and the registry of Guards built for it, and pushes each Guard its
// own resolved policy when the document moves.
//
// It is deliberately NOT a state registry: a Guard owns its stages and their
// state, and the Manager never resolves a request or shares one Guard's stages
// with another. Two Guards created for the same label are two independent
// instances — that is the point, not an accident.
//
// Safe for concurrent use.
type Manager struct {
	mu       sync.Mutex
	settings Settings
	guards   map[*server]struct{}
	closed   bool

	// opts are the process-wide construction options (a cluster limiter, a
	// fault stage); each Guard starts from them and a caller may add more.
	opts options

	// obs is the state plane shared by every guard this manager builds. The
	// manager is one per process (a container bean), so it is the natural owner.
	obs Observer
}

// NewManager returns an inbound manager with no document. Every Guard it
// creates before the first Apply resolves [DefaultPolicy], i.e. the
// pass-through.
//
// opts apply to every Guard this manager creates; a caller can add per-instance
// options through [Manager.GuardFor].
func NewManager(factory *ratelimit.Factory, opts ...Option) (*Manager, error) {
	if factory == nil {
		return nil, errutil.Explain(nil, "admission: manager requires a non-nil ratelimit.Factory")
	}
	o := options{factory: factory}
	for _, f := range opts {
		f(&o)
	}
	return &Manager{
		guards:   make(map[*server]struct{}),
		opts:     o,
		obs:      o.observer,
		settings: Settings{Default: DefaultPolicy()},
	}, nil
}

// DefaultPolicy is the policy an instance runs under when no document has been
// applied. Every field is zero, so no stage rejects anything.
func DefaultPolicy() Policy {
	return Policy{}
}

// Apply adopts s as the inbound document and pushes each registered Guard its
// resolved policy. A document identical to the current one is a no-op: a
// redundant push does not rebuild live stages.
//
// A policy that cannot be built (see [New]) rejects the document whole: no
// Guard is moved and the current document keeps serving.
func (m *Manager) Apply(s Settings) (err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || reflect.DeepEqual(m.settings, s) {
		return nil
	}

	// Build every guard's next generation before installing any of them: a
	// malformed policy rejects the document whole, leaving every guard on the
	// generation it was already serving.
	type update struct {
		g    *server
		st   *state
		rate ratelimit.Limiter // built only when the kind changed
	}
	updates := make([]update, 0, len(m.guards))
	defer func() {
		if err == nil {
			return
		}
		for _, u := range updates {
			if u.rate != nil {
				_ = u.rate.Close()
			}
		}
	}()
	for g := range m.guards {
		p, rule := resolvePolicy(s, g.id.Service)
		g.mu.Lock()
		if g.closed || (g.st != nil && g.st.policy == p && g.st.rule == rule) {
			g.mu.Unlock()
			continue
		}
		oldKind := g.rateKind
		g.mu.Unlock()
		st, err := buildState(p, rule)
		if err != nil {
			return err
		}
		if st.kind != "" {
			// Building the counter proves the kind exists; Validate proves the
			// backend can actually serve this knob combination.
			if err := m.opts.factory.Validate(st.kind, st.rate); err != nil {
				return errutil.Explain(err, "admission: rate-limit policy for service %q", g.id.Service)
			}
		}
		u := update{g: g, st: st}
		if oldKind != st.kind {
			if u.rate, err = newRate(m.opts.factory, st.kind, g.id.Service); err != nil {
				return err
			}
		}
		updates = append(updates, u)
	}

	m.settings = s
	var retired []ratelimit.Limiter
	for _, u := range updates {
		installed := false
		u.g.mu.Lock()
		if !u.g.closed {
			if u.g.rateKind != u.st.kind {
				if u.g.rate != nil {
					retired = append(retired, u.g.rate)
				}
				u.g.rateKind = u.st.kind
				u.g.rate = u.rate
				installed = true
			}
			u.g.st = u.st
		}
		u.g.mu.Unlock()
		if u.rate != nil && !installed {
			// The guard closed while this generation was built; the counter
			// never reached it.
			retired = append(retired, u.rate)
		}
	}
	for _, l := range retired {
		_ = l.Close()
	}
	return nil
}

// GuardFor creates the Guard for one server instance and registers it for
// future pushes. The Guard snapshots the current settings at creation, so a
// Guard wired after Apply still starts under the live document.
//
// An error means the resolved policy cannot be built (see [New]); the Guard is
// then not created. [Apply] admits only buildable documents, so a normal
// manager-driven call succeeds — the error is carried so that construction
// stays honest about what it can reject.
func (m *Manager) GuardFor(id Identity, opts ...Option) (Guard, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := m.opts
	for _, f := range opts {
		f(&o)
	}
	p, rule := resolvePolicy(m.settings, id.Service)
	st, err := buildState(p, rule)
	if err != nil {
		return nil, err
	}
	if st.kind != "" {
		if err := o.factory.Validate(st.kind, st.rate); err != nil {
			return nil, errutil.Explain(err, "admission: rate-limit policy for service %q", id.Service)
		}
	}
	rate, err := newRate(o.factory, st.kind, id.Service)
	if err != nil {
		return nil, err
	}
	s := &server{
		id: id, opts: o, mgr: m, st: st, obs: m.obs,
		rate:     rate,
		rateKind: st.kind,
	}
	if m.closed {
		// A Guard created on a closed manager is returned closed and is never
		// registered, so release its counter here rather than leak it.
		s.closed = true
		if rate != nil {
			_ = rate.Close()
		}
		s.rate, s.rateKind = nil, ""
	} else {
		m.guards[s] = struct{}{}
	}
	return s, nil
}

// Close closes every registered Guard and empties the registry. It does not
// reset the Settings: a manager that is closed is done.
func (m *Manager) Close() error {
	m.mu.Lock()
	m.closed = true
	guards := make([]*server, 0, len(m.guards))
	for g := range m.guards {
		guards = append(guards, g)
	}
	m.guards = make(map[*server]struct{})
	m.mu.Unlock()

	for _, g := range guards {
		g.closeLocal()
	}
	if m.obs != nil {
		_ = m.obs.Close()
	}
	return nil
}

// PolicyFor returns the policy the label currently resolves to: the first
// matching Rule, else Default. It is the read-side counterpart of the push, for
// a caller that needs the policy without building a Guard (an adapter mapping
// knobs, a test).
func (m *Manager) PolicyFor(label string) Policy {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, _ := resolvePolicy(m.settings, label)
	return p
}

// unregister removes a Guard that closed itself.
func (m *Manager) unregister(s *server) {
	m.mu.Lock()
	delete(m.guards, s)
	m.mu.Unlock()
}

// resolvePolicy is the inbound matching rule: the first Rule whose Service
// equals the instance label, else the default. It returns the matched rule's
// label so a Result can name it.
func resolvePolicy(s Settings, service string) (Policy, string) {
	for _, r := range s.Rules {
		if r.Service == service {
			return r.Policy, r.Service
		}
	}
	return s.Default, ""
}
