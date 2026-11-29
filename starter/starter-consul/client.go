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

package StarterConsul

import (
	"context"

	"github.com/hashicorp/consul/api"
	"go-spring.org/stdlib/errutil"
)

// Client is our concrete Consul client: the SDK calls the capability starters
// drive, with context made EXPLICIT (the SDK takes it through QueryOptions;
// here it is a parameter) so a future interceptor — retry, metrics, audit —
// can wrap these methods without touching any caller.
//
// It is a STRUCT, not an interface: callers hold *Client and tests stub its
// methods with gs-mock's struct-method mocking (the receiver is the first
// parameter, ctx the second — exactly the shape that seam accepts).
//
// The parameter and result types stay the SDK's on purpose: this layer owns
// the API surface, not a domain model. The raw sub-clients and sessions are
// deliberately absent — a wrapper cannot see inside them — with one documented
// escape hatch, [Client.NewLock].
type Client struct {
	raw *api.Client
}

// Config translates s into the SDK's api.Config: the one place the connection
// settings become an agent config. TLS.Enabled implies the https scheme unless
// a non-http scheme was named, and the TLS material maps only when enabled, so
// an untouched config behaves exactly as before.
func Config(s Settings) *api.Config {
	scheme := s.Scheme
	if scheme == "" {
		scheme = "http"
	}
	if s.TLS.Enabled && scheme == "http" {
		scheme = "https"
	}
	cfg := &api.Config{
		Address:    s.Address,
		Scheme:     scheme,
		Datacenter: s.Datacenter,
		Token:      s.Token,
		Namespace:  s.Namespace,
	}
	if s.TLS.Enabled {
		cfg.TLSConfig = api.TLSConfig{
			Address:            s.TLS.ServerName,
			CAFile:             s.TLS.CAFile,
			CertFile:           s.TLS.CertFile,
			KeyFile:            s.TLS.KeyFile,
			InsecureSkipVerify: s.TLS.InsecureSkipVerify,
		}
	}
	return cfg
}

// New builds the SDK-backed [Client] from s. Construction does not dial — the
// SDK connects on first use — so callers that want fail-fast startup call
// [Client.Probe] next.
func New(s Settings) (*Client, error) {
	raw, err := api.NewClient(Config(s))
	if err != nil {
		return nil, errutil.Explain(err, "consul: create client for %s failed", s.Address)
	}
	return &Client{raw: raw}, nil
}

// withCtx stages ctx on a query options value, copying it so the caller's value
// is never mutated.
func withCtx(q *api.QueryOptions, ctx context.Context) *api.QueryOptions {
	if q == nil {
		q = &api.QueryOptions{}
	}
	return q.WithContext(ctx)
}

// Get reads one KV pair. It is the config provider's read and, with
// WaitIndex/WaitTime in q, its blocking watch.
func (c *Client) Get(ctx context.Context, key string, q *api.QueryOptions) (*api.KVPair, *api.QueryMeta, error) {
	return c.raw.KV().Get(key, withCtx(q, ctx))
}

// HealthService lists healthy instances of one service — the discovery read
// and its blocking watch.
func (c *Client) HealthService(ctx context.Context, name, tag string, passingOnly bool, q *api.QueryOptions) ([]*api.ServiceEntry, *api.QueryMeta, error) {
	return c.raw.Health().Service(name, tag, passingOnly, withCtx(q, ctx))
}

// ServiceRegister / ServiceDeregister / UpdateTTL are the registry writes:
// upsert the service-and-check definition, drop it, and pass its TTL check.
func (c *Client) ServiceRegister(_ context.Context, reg *api.AgentServiceRegistration) error {
	return c.raw.Agent().ServiceRegister(reg)
}

func (c *Client) ServiceDeregister(_ context.Context, serviceID string) error {
	return c.raw.Agent().ServiceDeregister(serviceID)
}

func (c *Client) UpdateTTL(_ context.Context, checkID, output, status string) error {
	return c.raw.Agent().UpdateTTL(checkID, output, status)
}

// NewLock builds a Consul lock handle. It is the escape hatch: the SDK's
// *api.Lock runs its own session and blocking-query loop, so a wrapper cannot
// see inside a held lock.
func (c *Client) NewLock(_ context.Context, opts *api.LockOptions) (*api.Lock, error) {
	return c.raw.LockOpts(opts)
}

// Probe checks that the agent answers one catalog listing — the fail-fast
// startup check a capability starter runs when its `ping` switch is on.
func (c *Client) Probe(ctx context.Context) error {
	if _, _, err := c.raw.Catalog().Services(withCtx(nil, ctx)); err != nil {
		return errutil.Explain(err, "consul: probe agent failed")
	}
	return nil
}
