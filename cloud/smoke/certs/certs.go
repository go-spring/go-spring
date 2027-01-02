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

// Package certs writes the certificates a TLS example runs on: a self-signed
// CA, a server certificate for 127.0.0.1 and a client certificate signed by
// that CA. They are generated at startup rather than committed, so an example
// ships no private key and never expires.

package certs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"go-spring.org/cloud/smoke"
)

// Client returns the HTTP client a TLS example's self-test calls the server
// with: it trusts files.CA, ignores proxy environment variables so a proxy in
// the developer's shell cannot intercept the request, and requires TLS 1.2 or
// newer. When files carries both ClientCert and ClientKey it presents that
// pair, so the same call serves a mutual-TLS server; pass Files{CA: files.CA}
// for a client that trusts the CA without a client certificate, or
// Files{CA: files.RogueCA} to verify against the wrong CA. It fails the test
// when a file cannot be read or parsed.
func Client(files Files) *http.Client {
	caPEM, err := os.ReadFile(files.CA)
	if err != nil {
		smoke.Fail("read CA: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		smoke.Fail("no certificate in %s", files.CA)
	}
	tlsCfg := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	if files.ClientCert != "" && files.ClientKey != "" {
		pair, err := tls.LoadX509KeyPair(files.ClientCert, files.ClientKey)
		if err != nil {
			smoke.Fail("load client pair: %v", err)
		}
		tlsCfg.Certificates = []tls.Certificate{pair}
	}
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy:           nil,
			TLSClientConfig: tlsCfg,
		},
	}
}

// Options names what differs between examples; the zero value is a
// mutual-TLS setup for 127.0.0.1.
type Options struct {
	// DNS lists extra subject-alternative names for the server certificate,
	// for a client that dials the server by name.
	DNS []string
	// RogueCA also writes a second CA nothing presents, as rogue-ca.crt: a
	// client that trusts it fails verification in the handshake.
	RogueCA bool
}

// Files are the paths written, relative to dir; RogueCA is empty unless
// Options.RogueCA is set.
type Files struct {
	CA         string
	ServerCert string
	ServerKey  string
	ClientCert string
	ClientKey  string
	RogueCA    string
}

// Write generates the certificates under dir — replacing whatever is there —
// and returns their paths. A relative dir is taken from the directory of the
// file that calls Write, so the example's certs/ is found wherever the binary
// is started from. The server certificate is valid for 127.0.0.1 and
// Options.DNS; the client certificate is signed by the same CA, so a server
// configured with that CA requires and verifies it: mutual TLS.
func Write(dir string, opt Options) (Files, error) {
	if !filepath.IsAbs(dir) {
		if _, file, _, ok := runtime.Caller(1); ok {
			dir = filepath.Join(filepath.Dir(file), dir)
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		return Files{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Files{}, err
	}

	caKey, caCert, err := newCA("go-spring tls example CA")
	if err != nil {
		return Files{}, err
	}
	sCert, sKey, err := newLeaf(caCert, caKey, "server", []net.IP{net.ParseIP("127.0.0.1")}, opt.DNS,
		x509.ExtKeyUsageServerAuth)
	if err != nil {
		return Files{}, err
	}
	cCert, cKey, err := newLeaf(caCert, caKey, "client", nil, nil, x509.ExtKeyUsageClientAuth)
	if err != nil {
		return Files{}, err
	}

	var rogueCert *x509.Certificate
	if opt.RogueCA {
		if _, rogueCert, err = newCA("go-spring rogue CA"); err != nil {
			return Files{}, err
		}
	}

	files := Files{
		CA:         filepath.Join(dir, "ca.crt"),
		ServerCert: filepath.Join(dir, "server.crt"),
		ServerKey:  filepath.Join(dir, "server.key"),
		ClientCert: filepath.Join(dir, "client.crt"),
		ClientKey:  filepath.Join(dir, "client.key"),
	}
	sKeyPEM, err := pemKey(sKey)
	if err != nil {
		return Files{}, err
	}
	cKeyPEM, err := pemKey(cKey)
	if err != nil {
		return Files{}, err
	}
	writes := []write{
		{files.CA, pemCert(caCert), 0o644},
		{files.ServerCert, pemCert(sCert), 0o644},
		{files.ServerKey, sKeyPEM, 0o600},
		{files.ClientCert, pemCert(cCert), 0o644},
		{files.ClientKey, cKeyPEM, 0o600},
	}
	if rogueCert != nil {
		files.RogueCA = filepath.Join(dir, "rogue-ca.crt")
		writes = append(writes, write{files.RogueCA, pemCert(rogueCert), 0o644})
	}
	for _, w := range writes {
		if err := os.WriteFile(w.path, w.data, w.mode); err != nil {
			return Files{}, err
		}
	}
	return files, nil
}

// write is one file Write puts on disk.
type write struct {
	path string
	data []byte
	mode os.FileMode
}

// newCA returns a self-signed CA valid for ten years.
func newCA(name string) (*ecdsa.PrivateKey, *x509.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serialNumber, err := serial()
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serialNumber,
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	cert, err := create(tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	return key, cert, nil
}

// newLeaf returns a certificate signed by ca, valid for ips and dns, for one
// extended usage.
func newLeaf(ca *x509.Certificate, caKey *ecdsa.PrivateKey, name string, ips []net.IP, dns []string,
	usage x509.ExtKeyUsage) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serialNumber, err := serial()
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serialNumber,
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{usage},
		IPAddresses:  ips,
		DNSNames:     dns,
	}
	cert, err := create(tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

// create signs tmpl with the issuer's key and parses the result.
func create(tmpl, issuer *x509.Certificate, pub any, issuerKey *ecdsa.PrivateKey) (*x509.Certificate, error) {
	der, err := x509.CreateCertificate(rand.Reader, tmpl, issuer, pub, issuerKey)
	if err != nil {
		return nil, err
	}
	return x509.ParseCertificate(der)
}

func serial() (*big.Int, error) {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("generate serial number: %w", err)
	}
	return n, nil
}

func pemCert(cert *x509.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
}

func pemKey(key *ecdsa.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("marshal private key: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), nil
}
