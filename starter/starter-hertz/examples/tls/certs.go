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

package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// The generated certificate paths, relative to this example's directory and
// named by conf/app.properties.
const (
	caFile     = "certs/ca.crt"
	serverCert = "certs/server.crt"
	serverKey  = "certs/server.key"
	clientCert = "certs/client.crt"
	clientKey  = "certs/client.key"
)

// certDir is where the certificates above are written. They are generated
// rather than committed, so the example never ships a private key and never
// expires; .gitignore keeps the directory out of the repository.
const certDir = "certs"

// writeCerts generates a CA, a server certificate for 127.0.0.1 and a client
// certificate signed by that CA. The server's ca-file names the CA, which
// makes it require and verify client certificates; the smoke client presents
// the client pair, which is mutual TLS.
func writeCerts() error {
	if err := os.MkdirAll(certDir, 0o755); err != nil {
		return err
	}

	caKey, caCert, err := newCA()
	if err != nil {
		return err
	}
	sCert, sKey, err := newLeaf(caCert, caKey, "server", []net.IP{net.ParseIP("127.0.0.1")},
		x509.ExtKeyUsageServerAuth)
	if err != nil {
		return err
	}
	cCert, cKey, err := newLeaf(caCert, caKey, "client", nil, x509.ExtKeyUsageClientAuth)
	if err != nil {
		return err
	}

	files := map[string][]byte{
		"ca.crt":     pemCert(caCert),
		"server.crt": pemCert(sCert),
		"server.key": pemKey(sKey),
		"client.crt": pemCert(cCert),
		"client.key": pemKey(cKey),
	}
	for name, data := range files {
		mode := os.FileMode(0o644)
		if filepath.Ext(name) == ".key" {
			mode = 0o600
		}
		if err := os.WriteFile(filepath.Join(certDir, name), data, mode); err != nil {
			return err
		}
	}
	return nil
}

// newCA returns a self-signed CA valid for ten years.
func newCA() (*ecdsa.PrivateKey, *x509.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: "starter-gin tls example CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	return key, cert, nil
}

// newLeaf returns a certificate signed by ca for one usage.
func newLeaf(ca *x509.Certificate, caKey *ecdsa.PrivateKey, name string,
	ips []net.IP, usage x509.ExtKeyUsage) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{usage},
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

func serial() *big.Int {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		panic(fmt.Sprintf("generate serial number: %v", err))
	}
	return n
}

func pemCert(cert *x509.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
}

func pemKey(key *ecdsa.PrivateKey) []byte {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		panic(fmt.Sprintf("marshal private key: %v", err))
	}
	return pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
}
