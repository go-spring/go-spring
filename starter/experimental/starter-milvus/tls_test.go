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

package StarterMilvus

import (
	"context"
	"crypto/tls"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/milvus-io/milvus-sdk-go/v2/client"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/credentials"
)

// newTLSGRPCServer starts a gRPC server with no services on a TLS listener
// whose certificate is the httptest one, and returns the listener's address
// and the PEM of the certificate the client is to trust. A gRPC handshake is
// the whole conversation a Milvus client has with its server before the first
// RPC, so this stands in for Milvus as far as TLS is concerned.
func newTLSGRPCServer(t *testing.T) (string, []byte) {
	t.Helper()
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	cert := srv.TLS.Certificates[0]

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	gs := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
	})))
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(gs.Stop)

	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
	return lis.Addr().String(), caPEM
}

// waitConnState connects cc and returns as soon as it is in one of the
// wanted states, or fails the test when it never gets there.
func waitConnState(t *testing.T, cc *grpc.ClientConn, want ...connectivity.State) connectivity.State {
	t.Helper()
	cc.Connect()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		s := cc.GetState()
		for _, w := range want {
			if s == w {
				return s
			}
		}
		if !cc.WaitForStateChange(ctx, s) {
			t.Fatalf("connection stuck in %s, wanted one of %v", s, want)
		}
	}
}

// TestNewClientTLS proves the tls block reaches the gRPC connection through
// the SDK's own option assembly: the client built with the block trusts the
// listener's certificate and connects, while the client built without the
// block is plaintext and ends in TransientFailure against the same listener.
// The SDK prepends its insecure credentials before DialOptions; the block's
// credentials come last and win.
func TestNewClientTLS(t *testing.T) {
	addr, caPEM := newTLSGRPCServer(t)
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	assert.Error(t, os.WriteFile(caFile, caPEM, 0o600)).Nil()

	on, err := NewClient(context.Background(), Config{
		Addr: addr,
		TLS:  security.TLSConfig{Enabled: true, CAFile: caFile},
	}, newTestRuntime(t))
	assert.Error(t, err).Nil()
	assert.That(t, waitConnState(t, on.Client.(*client.GrpcClient).Conn,
		connectivity.Ready, connectivity.TransientFailure)).Equal(connectivity.Ready)
	assert.Error(t, on.Close()).Nil()

	off, err := NewClient(context.Background(), Config{Addr: addr}, newTestRuntime(t))
	assert.Error(t, err).Nil()
	assert.That(t, waitConnState(t, off.Client.(*client.GrpcClient).Conn,
		connectivity.Ready, connectivity.TransientFailure)).Equal(connectivity.TransientFailure)
	assert.Error(t, off.Close()).Nil()
}

// TestNewClientTLSBadCA: a CA file that cannot be read fails construction
// instead of silently connecting without it.
func TestNewClientTLSBadCA(t *testing.T) {
	_, err := NewClient(context.Background(), Config{
		Addr: "127.0.0.1:1",
		TLS:  security.TLSConfig{Enabled: true, CAFile: filepath.Join(t.TempDir(), "missing.pem")},
	}, newTestRuntime(t))
	assert.Error(t, err).Matches("milvus: build tls")
}
