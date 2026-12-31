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

// client.go is the resource entity + lifecycle of this starter: the Client the
// Milvus connection is injected as. The Milvus SDK is gRPC-based and accepts
// dial options, so the per-RPC resilience guard is installed as a client
// interceptor chain (see guard.go) — every RPC the wrapper's raw client issues
// is protected without opt-in at the call site, matching the transparent
// per-request stance of the other NoSQL starters.

package StarterMilvus

import (
	"context"

	"github.com/milvus-io/milvus-sdk-go/v2/client"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/stdlib/errutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// tlsDialOptions maps the tls block onto the SDK's DialOptions: the client
// *tls.Config as transport credentials, or nothing when the block is off.
//
// The SDK installs its own transport credentials first (insecure, or an empty
// TLS config for an https:// address) and appends DialOptions after them; grpc
// keeps the last credentials set, so the block's credentials are the ones the
// connection uses. Both SDK clients the constructor builds carry them.
func tlsDialOptions(c Config) ([]grpc.DialOption, error) {
	tlsCfg, err := c.TLS.BuildClient()
	if err != nil {
		return nil, errutil.Explain(err, "milvus: build tls")
	}
	if tlsCfg == nil {
		return nil, nil
	}
	return []grpc.DialOption{grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg))}, nil
}

// Client is the bean Milvus connections are injected as. The raw SDK client is
// embedded, not held in an unexported field: the guard rides gRPC client
// interceptors installed on that client's own dial options, so there is nothing
// to intercept in the wrapper and the SDK's whole interface is promoted as-is.
// [NewClient] remains the only constructor, so a client can never exist without
// its config.
type Client struct {
	// client.Client is the raw SDK client, embedded so its whole interface is
	// promoted. The guard rides the gRPC interceptors on the client's own dial
	// options (see guard.go), so nothing here needs to re-declare the SDK's
	// methods.
	client.Client

	// raw is the ungoverned probe client: a second SDK client dialed without
	// the guard interceptors, so HealthCheck bypasses governance by
	// construction. gRPC installs interceptors per connection at dial time, so
	// this is the only way to keep a probe road that never enters the guard.
	raw client.Client

	// slot is the per-RPC guard every connection consults; the call chain (and
	// the executor it owns) lives on it.
	slot *guardSlot
}

// SetCallWrapper installs wrap over the client's RPC chain from now on. wrap is
// handed the current head and must return a layer that delegates down to it — a
// layer that cuts the call off would bypass the executor.
//
// Build-time only: call it after the client is assembled and before the first
// RPC.
func (o *Client) SetCallWrapper(wrap func(InnerCall) InnerCall) {
	o.slot.wrap(wrap)
}

// NewClient builds a complete Client — connection, identity, guard and
// governance — from cfg and the container's facilities. Construction does not
// dial: the SDK clients are built with grpc.WithBlock() dropped and
// DisableConn set, so gRPC connects lazily on the first RPC (the SDK's
// constructor Connect handshake is skipped). The guard is a gRPC interceptor
// chain carried on the dial options (see guard.go), and dial options are fixed
// the moment the SDK client is created, so the ordering "install the guard,
// then dial" is this constructor's to own. That is also why the guard slot
// stays private — an exported seam taking an unexported *guardSlot could not
// be called from outside the package, so it would be an exported name in
// appearance only.
//
// runtime carries the container's facilities (see [outbound.Runtime]), and is
// applied HERE so a Client cannot exist half-assembled: there is no Init step,
// no later patching, and nothing the container has to remember to call. A
// hand-built client must supply a [outbound.Runtime] over a
// [resilience.Manager]: [outbound.Runtime.ExecutorFor] is required, so a nil
// runtime is a construction error — [outbound.Runtime.ExecutorFor] panics —
// never a graceful downgrade to an unprotected client.
//
// The executor is resolved through [outbound.Runtime.ExecutorFor] and handed
// to the slot before any RPC can flow, so every subsequent business call
// already runs under the guard. The probe gets its own unguarded SDK connection
// (raw) for [HealthCheck]. The manager resolves its backing executor lazily, on
// each Execute, so the call order relative to the runtime's wiring is irrelevant.
func NewClient(ctx context.Context, cfg Config, runtime *outbound.Runtime) (*Client, error) {
	tlsOpts, err := tlsDialOptions(cfg)
	if err != nil {
		return nil, err
	}
	sdkCfg := client.Config{
		Address:  cfg.Addr,
		Username: cfg.Username,
		Password: cfg.Password,
		DBName:   cfg.Database,
		// Both SDK clients are built without dialing: lazyDialOptions drops
		// grpc.WithBlock() and DisableConn skips the SDK's constructor Connect
		// RPC, so construction never blocks on an unavailable backend; gRPC
		// connects lazily on the first RPC. The probe client still gets the
		// SDK's default options and auth metadata but no guard interceptors.
		// Both carry the tls block's credentials, appended last.
		DisableConn: true,
		DialOptions: append(lazyDialOptions(), tlsOpts...),
	}
	probe, err := client.NewClient(ctx, sdkCfg)
	if err != nil {
		return nil, errutil.Explain(err, "milvus: create probe client")
	}
	slot := &guardSlot{}
	sdkCfg.DialOptions = append(guardDialOptions(slot), tlsOpts...)
	cl, err := client.NewClient(ctx, sdkCfg)
	if err != nil {
		_ = probe.Close()
		return nil, errutil.Explain(err, "milvus: create client")
	}
	service := label.ServiceLabel("milvus", cfg.Addr)
	exec := runtime.ExecutorFor("milvus", service, nil, cfg.TimeoutRetry)
	slot.apply(NewGuardCall(NewRawCall(), exec, service), runtime.Traffic)
	return &Client{Client: cl, raw: probe, slot: slot}, nil
}

// Close releases the resilience executor (if governance was applied) and
// closes both connections (governed and raw probe). It is the gs destroy
// method.
func (o *Client) Close() error {
	if c, _ := o.slot.load(); c != nil {
		_ = c.Release()
	}
	// Client is the embedded SDK client: named explicitly because this method
	// shadows the SDK's Close it promotes.
	err := o.Client.Close()
	if perr := o.raw.Close(); err == nil {
		err = perr
	}
	return err
}
