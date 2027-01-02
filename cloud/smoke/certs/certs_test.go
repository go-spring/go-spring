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

package certs

import (
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"go-spring.org/stdlib/testing/assert"
)

func readCert(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	b, err := os.ReadFile(path)
	assert.That(t, err).Nil()
	block, _ := pem.Decode(b)
	assert.That(t, block).NotNil()
	assert.That(t, block.Type).Equal("CERTIFICATE")
	cert, err := x509.ParseCertificate(block.Bytes)
	assert.That(t, err).Nil()
	return cert
}

func readKey(t *testing.T, path string) *ecdsa.PrivateKey {
	t.Helper()
	b, err := os.ReadFile(path)
	assert.That(t, err).Nil()
	block, _ := pem.Decode(b)
	key, err := x509.ParseECPrivateKey(block.Bytes)
	assert.That(t, err).Nil()
	return key
}

func TestWrite(t *testing.T) {
	dir := t.TempDir()
	// A stale file from a previous run must not survive.
	assert.That(t, os.WriteFile(dir+"/stale", []byte("x"), 0o644)).Nil()

	files, err := Write(dir, Options{DNS: []string{"localhost"}, RogueCA: true})
	assert.That(t, err).Nil()
	_, err = os.Stat(dir + "/stale")
	assert.That(t, os.IsNotExist(err)).True()

	ca := readCert(t, files.CA)
	assert.That(t, ca.IsCA).True()
	server := readCert(t, files.ServerCert)
	client := readCert(t, files.ClientCert)

	// Both leaves chain to the CA...
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	_, err = server.Verify(x509.VerifyOptions{Roots: roots})
	assert.That(t, err).Nil()
	_, err = client.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	assert.That(t, err).Nil()

	// ...and each is good for one side of a mutual-TLS handshake only.
	assert.That(t, server.ExtKeyUsage).Equal([]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth})
	assert.That(t, client.ExtKeyUsage).Equal([]x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth})
	assert.That(t, server.IPAddresses[0].String()).Equal("127.0.0.1")
	assert.That(t, server.DNSNames).Equal([]string{"localhost"})
	_, err = client.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	assert.That(t, err).NotNil()

	// Each certificate matches the key written next to it.
	srvKey := readKey(t, files.ServerKey)
	assert.That(t, srvKey.PublicKey.Equal(server.PublicKey.(*ecdsa.PublicKey))).True()
	cliKey := readKey(t, files.ClientKey)
	assert.That(t, cliKey.PublicKey.Equal(client.PublicKey.(*ecdsa.PublicKey))).True()

	// The rogue CA verifies nothing the server presents.
	rogue := x509.NewCertPool()
	rogue.AddCert(readCert(t, files.RogueCA))
	_, err = server.Verify(x509.VerifyOptions{Roots: rogue})
	assert.That(t, err).NotNil()

	// Private keys are readable by the owner only.
	for _, key := range []string{files.ServerKey, files.ClientKey} {
		info, err := os.Stat(key)
		assert.That(t, err).Nil()
		assert.That(t, info.Mode().Perm()).Equal(os.FileMode(0o600))
	}
}

func TestWriteDefault(t *testing.T) {
	files, err := Write(t.TempDir(), Options{})
	assert.That(t, err).Nil()
	assert.That(t, files.RogueCA).Equal("")
	server := readCert(t, files.ServerCert)
	assert.That(t, server.DNSNames).Nil()
	assert.That(t, len(server.IPAddresses)).Equal(1)
}

func TestClient(t *testing.T) {
	files, err := Write(t.TempDir(), Options{DNS: []string{"localhost"}, RogueCA: true})
	assert.That(t, err).Nil()

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	pair, err := tls.LoadX509KeyPair(files.ServerCert, files.ServerKey)
	assert.That(t, err).Nil()
	caPEM, err := os.ReadFile(files.CA)
	assert.That(t, err).Nil()
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{pair},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pool,
	}
	srv.StartTLS()
	defer srv.Close()

	call := func(f Files) (int, error) {
		resp, err := Client(f).Get(srv.URL)
		if err != nil {
			return 0, err
		}
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	}

	// With the client pair the mutual-TLS server accepts the call.
	status, err := call(files)
	assert.That(t, err).Nil()
	assert.Number(t, status).Equal(http.StatusOK)

	// Without the pair the server rejects the handshake.
	_, err = call(Files{CA: files.CA})
	assert.That(t, err).NotNil()

	// Trusting the rogue CA fails verification even though the pair is sent.
	_, err = call(Files{CA: files.RogueCA, ClientCert: files.ClientCert, ClientKey: files.ClientKey})
	assert.That(t, err).NotNil()

	// The client ignores proxy environment variables and bounds the call.
	c := Client(files)
	tr, ok := c.Transport.(*http.Transport)
	assert.That(t, ok).True()
	assert.That(t, tr.Proxy == nil).True()
	assert.That(t, c.Timeout).Equal(5 * time.Second)
}
