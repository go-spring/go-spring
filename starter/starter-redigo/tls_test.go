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

package StarterRedigo

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	gredis "go-spring.org/cloud/redis"
	"go-spring.org/cloud/security"
	"go-spring.org/stdlib/testing/assert"
)

// TestDefaultDriverNegotiatesTLS pins the TLS half of the driver end to end:
// the configured certificate is presented and verified, and a command runs
// over the negotiated connection. A plaintext client never gets PONG.
func TestDefaultDriverNegotiatesTLS(t *testing.T) {
	cert, caPEM := selfSigned()
	ln := startTLSServer(t, cert)
	caFile := writeFile(t, "ca.pem", caPEM)

	cfg := Config{Addr: ln.Addr().String()}
	cfg.TLS = security.TLSConfig{Enabled: true, CAFile: caFile, ServerName: "localhost"}
	c, err := DefaultDriver{}.CreateClient(context.Background(), "test", cfg, newCenter(t, nil))
	assert.Error(t, err).Nil()
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	v, err := gredis.NewCmd[string](ctx, c.NewCommand("PING")).Result()
	assert.Error(t, err).Nil()
	assert.That(t, v).Equal("PONG")
}

// TestDefaultDriverTLSRejectsUntrustedServer pins the other half: with no CA
// configured, the self-signed certificate must fail the connection instead of
// silently falling back to cleartext.
func TestDefaultDriverTLSRejectsUntrustedServer(t *testing.T) {
	cert, _ := selfSigned()
	ln := startTLSServer(t, cert)

	cfg := Config{Addr: ln.Addr().String()}
	cfg.TLS = security.TLSConfig{Enabled: true, ServerName: "localhost"}
	c, err := DefaultDriver{}.CreateClient(context.Background(), "test", cfg, newCenter(t, nil))
	assert.Error(t, err).Nil()
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = gredis.NewCmd[string](ctx, c.NewCommand("PING")).Result()
	assert.That(t, err != nil).True()
	assert.String(t, err.Error()).Contains("certificate")
}

// startTLSServer runs a TLS listener whose payload is a minimal RESP peer:
// enough to answer the driver's first PING.
func startTLSServer(t *testing.T, cert tls.Certificate) net.Listener {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveRESP(conn)
		}
	}()
	return ln
}

func serveRESP(conn net.Conn) {
	defer conn.Close()
	br := bufio.NewReader(conn)
	for {
		args, err := readCommand(br)
		if err != nil {
			return
		}
		if len(args) == 0 {
			continue
		}
		if strings.EqualFold(args[0], "ping") {
			io.WriteString(conn, "+PONG\r\n")
		} else {
			io.WriteString(conn, "+OK\r\n")
		}
	}
}

// readCommand reads one RESP array-of-bulk-strings command — the only shape a
// client sends. Parsing the WHOLE command (not just its first line) keeps
// replies in step with requests.
func readCommand(br *bufio.Reader) ([]string, error) {
	line, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(line, "*") {
		return nil, fmt.Errorf("redis: not a command: %q", line)
	}
	n, err := strconv.Atoi(strings.TrimSpace(line[1:]))
	if err != nil {
		return nil, fmt.Errorf("redis: bad array header: %q", line)
	}
	args := make([]string, 0, n)
	for range n {
		head, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(head, "$") {
			return nil, fmt.Errorf("redis: bad bulk header: %q", head)
		}
		size, err := strconv.Atoi(strings.TrimSpace(head[1:]))
		if err != nil {
			return nil, fmt.Errorf("redis: bad bulk header: %q", head)
		}
		buf := make([]byte, size+2) // payload + CRLF
		if _, err := io.ReadFull(br, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

func writeFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// selfSigned mints a localhost certificate and returns it with its PEM, so a
// client can either trust it or be checked against it.
func selfSigned() (tls.Certificate, []byte) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "localhost"},
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		panic(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		panic(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		panic(err)
	}
	return cert, certPEM
}
