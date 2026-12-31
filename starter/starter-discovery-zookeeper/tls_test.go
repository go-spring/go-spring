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

package StarterDiscoveryZookeeper

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/testing/assert"
)

// newTLSListener starts a TLS listener bound to 127.0.0.1:0 with the httptest
// certificate, accepts connections until the test end and drains each one
// (nothing is answered past the handshake, since a ZooKeeper session is not
// what these tests are about), and returns the listener's address, the PEM of
// its certificate and a counter of the handshakes completed. Accept on a
// tls.Listener returns only once the client has spoken TLS, so the counter is
// the proof that a client dialed with TLS.
func newTLSListener(t *testing.T) (addr string, caPEM []byte, handshakes *atomic.Int64) {
	t.Helper()
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	cert := srv.TLS.Certificates[0]

	raw, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	lis := tls.NewListener(raw, &tls.Config{Certificates: []tls.Certificate{cert}})
	count := &atomic.Int64{}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			conn, err := lis.Accept()
			if err != nil {
				return
			}
			count.Add(1)
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
			// The server side of a TLS 1.3 handshake finishes its bookkeeping
			// on the first read, so drain what the client sends.
			go func() { _, _ = io.Copy(io.Discard, conn) }()
		}
	}()
	t.Cleanup(func() {
		_ = lis.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	})

	caPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
	return raw.Addr().String(), caPEM, count
}

// TestTLSDialerHandshake: the dialer built from a *tls.Config completes the
// handshake against the TLS listener within the timeout it is handed, and
// hands back the tls.Conn the handshake produced.
func TestTLSDialerHandshake(t *testing.T) {
	addr, caPEM, _ := newTLSListener(t)
	pool := x509.NewCertPool()
	assert.That(t, pool.AppendCertsFromPEM(caPEM)).True()

	conn, err := tlsDialer(&tls.Config{RootCAs: pool})("tcp", addr, time.Second)
	assert.Error(t, err).Nil()
	defer func() { _ = conn.Close() }()
	state := conn.(*tls.Conn).ConnectionState()
	assert.That(t, state.HandshakeComplete).True()
}

// TestConnectZookeeperTLS proves the tls block reaches the ensemble session
// through the real connect path: with the block on, the client the library
// dials completes the TLS handshake (the listener sees it) because it trusts
// the block's CA file, whereas the dialer alone cannot — the same address dialed
// without the CA is refused by the client's own verification.
func TestConnectZookeeperTLS(t *testing.T) {
	addr, caPEM, handshakes := newTLSListener(t)
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	assert.Error(t, os.WriteFile(caFile, caPEM, 0o600)).Nil()

	conn, _, err := connectZookeeper(context.Background(), ZookeeperConfig{
		Servers:        []string{addr},
		SessionTimeout: time.Second,
		TLS:            security.TLSConfig{Enabled: true, CAFile: caFile},
	})
	assert.Error(t, err).Nil()
	defer conn.Close()

	deadline := time.Now().Add(5 * time.Second)
	for handshakes.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the ensemble session never completed a TLS handshake")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Without the CA the client side of the handshake refuses the server.
	_, err = tlsDialer(&tls.Config{})("tcp", addr, time.Second)
	assert.Error(t, err).NotNil()

	// A CA file that cannot be read fails before any dial.
	_, _, err = connectZookeeper(context.Background(), ZookeeperConfig{
		Servers: []string{addr},
		TLS:     security.TLSConfig{Enabled: true, CAFile: filepath.Join(t.TempDir(), "missing.pem")},
	})
	assert.Error(t, err).Matches("discovery-zookeeper: build tls")
}
