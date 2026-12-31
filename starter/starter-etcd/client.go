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

// Package StarterEtcd is the shared etcd adapter for the etcd-backed starters
// (config, discovery, governance, lock): the ONE definition of the connection
// block ([Settings]) and of how a clientv3 client is built from it.
//
// It is a COMPONENT starter, not a leaf one: it declares no init(), registers
// no bean, and importing it is inert. A capability starter embeds [Settings]
// anonymously in its own config block — the fields bind FLAT, so the existing
// property keys (`endpoints`, `username`, `dial-timeout`, `tls.*`, ...) are
// unchanged — and calls [New] / [Probe] from its own constructor. Each
// capability starter still owns its client and closes it; nothing is shared at
// runtime, only the adapter code is.
//
// Do not add capability policy here: lease TTLs, key prefixes and document
// keys belong to the capability that means them. The shared ping/health
// switches live in [Settings], consumed by each capability constructor rather
// than by [New] / [Probe].
package StarterEtcd

import (
	"context"
	"strings"

	"go-spring.org/stdlib/errutil"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/client/v3/concurrency"
)

// Client is our concrete etcd client: the SDK calls the capability starters
// drive, with context already a parameter of every method, so a future
// interceptor — retry, metrics, audit — can wrap them without touching any
// caller. It is a STRUCT, not an interface: callers hold *Client and tests
// stub its methods with gs-mock's struct-method mocking (the receiver is the
// first parameter, ctx the second — exactly that seam's shape).
//
// The parameter and result types stay the SDK's on purpose: this layer owns the
// API surface, not a domain model. A lease session runs its own renewal loop
// inside the SDK, so a wrapper cannot see inside one — that is [Client.NewSession]'s
// documented escape hatch.
//
// Per-call SDK errors are returned VERBATIM: only this layer's own boundaries
// ([ClientParam], [Client.Probe]) add context. The capability layer is the one
// that knows what a call means (register, resolve, ...) and wraps it there —
// don't grow per-call annotations here.
type Client struct {
	raw *clientv3.Client
}

// ClientParam translates s into the SDK's clientv3.Config. It touches no
// network — not even a TLS handshake; the TLS material is only LOADED here.
//
// This is also the boundary for a DIRECTLY built Settings: an empty endpoint
// list is rejected here. The binding path already rejects it (see [Settings]),
// so this guards literal callers only. A disabled TLS block maps to a nil
// *tls.Config, keeping the SDK's plaintext default.
func ClientParam(s Settings) (clientv3.Config, error) {
	if len(s.Endpoints) == 0 {
		return clientv3.Config{}, errutil.Explain(nil, "etcd: endpoints is required (host:port, comma-separated for a cluster)")
	}
	tlsCfg, err := s.TLS.BuildClient()
	if err != nil {
		return clientv3.Config{}, errutil.Explain(err, "etcd: build TLS")
	}
	return clientv3.Config{
		Endpoints:   s.Endpoints,
		Username:    s.Username,
		Password:    s.Password,
		DialTimeout: s.DialTimeout,
		TLS:         tlsCfg,
	}, nil
}

// New builds the SDK-backed [Client] from s. Construction is LAZY: clientv3
// dials on first use, so success here only says the settings passed
// [ClientParam]. Callers that want fail-fast startup call [Client.Probe] next.
func New(s Settings) (*Client, error) {
	param, err := ClientParam(s)
	if err != nil {
		return nil, err
	}
	raw, err := clientv3.New(param)
	if err != nil {
		return nil, errutil.Explain(err, "etcd: create client for %s failed", strings.Join(s.Endpoints, ","))
	}
	return &Client{raw: raw}, nil
}

// Get reads one key (and, with clientv3 options, a range's worth).
func (c *Client) Get(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.GetResponse, error) {
	return c.raw.Get(ctx, key, opts...)
}

// Watch streams changes to a key. The caller owns the channel's consumption.
func (c *Client) Watch(ctx context.Context, key string, opts ...clientv3.OpOption) clientv3.WatchChan {
	return c.raw.Watch(ctx, key, opts...)
}

// Grant creates a lease. It is the registry's first write step.
func (c *Client) Grant(ctx context.Context, ttl int64) (*clientv3.LeaseGrantResponse, error) {
	return c.raw.Grant(ctx, ttl)
}

// Put writes key under lease. The lease is a parameter rather than the SDK's
// clientv3.WithLease OpOption because an OpOption's fields are unexported:
// nothing outside the SDK — a double included — could read back which lease a
// write was bound to.
func (c *Client) Put(ctx context.Context, key, val string, lease clientv3.LeaseID) (*clientv3.PutResponse, error) {
	return c.raw.Put(ctx, key, val, clientv3.WithLease(lease))
}

// Revoke releases a lease and, with it, everything written under it.
func (c *Client) Revoke(ctx context.Context, id clientv3.LeaseID) (*clientv3.LeaseRevokeResponse, error) {
	return c.raw.Revoke(ctx, id)
}

// KeepAlive renews a lease until the returned channel's context ends.
func (c *Client) KeepAlive(ctx context.Context, id clientv3.LeaseID) (<-chan *clientv3.LeaseKeepAliveResponse, error) {
	return c.raw.KeepAlive(ctx, id)
}

// Status asks one endpoint for its member status — the health probe's call.
func (c *Client) Status(ctx context.Context, endpoint string) (*clientv3.StatusResponse, error) {
	return c.raw.Status(ctx, endpoint)
}

// NewSession opens a lease-backed session (its own keep-alive loop) for the
// lock backend. It is the escape hatch: everything inside a session is the
// SDK's, invisible to a wrapper.
func (c *Client) NewSession(ttl int) (*concurrency.Session, error) {
	return concurrency.NewSession(c.raw, concurrency.WithTTL(ttl))
}

// Probe checks that a cluster member answers — the fail-fast startup check a
// capability starter runs when its `ping` switch is on. A Status call against
// the first configured endpoint proves the credentials and TLS material work,
// so a bad configuration surfaces at boot rather than on first use. The
// endpoint is the client's own: callers never name it. It sets no timeout of
// its own: the caller owns the deadline through ctx (a startup caller derives
// it from its own `ping-timeout` key).
func (c *Client) Probe(ctx context.Context) error {
	endpoint := c.raw.Endpoints()[0]
	if _, err := c.raw.Status(ctx, endpoint); err != nil {
		return errutil.Explain(err, "etcd: startup probe failed for %s", endpoint)
	}
	return nil
}

// Close releases the client and its connections.
func (c *Client) Close() error {
	return c.raw.Close()
}
