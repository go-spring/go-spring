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

package StarterGormPostgreSQL

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// TestDSN pins the space-separated key=value PostgreSQL DSN: base fields in a
// fixed order, then the optional SSL material, timezone and connect timeout.
func TestDSN(t *testing.T) {
	c := Config{
		Host: "127.0.0.1", Port: "5432", User: "postgres",
		Password: "secret", DB: "app", SSLMode: "disable",
	}
	got := c.DSN()
	want := "host=127.0.0.1 port=5432 user=postgres password=secret dbname=app sslmode=disable"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}

	c.SSLRootCert, c.SSLCert, c.SSLKey = "/ca.pem", "/cert.pem", "/key.pem"
	c.TimeZone = "Asia/Shanghai"
	c.ConnectTimeout = 3 * time.Second
	got = c.DSN()
	for _, part := range []string{
		"sslrootcert=/ca.pem", "sslcert=/cert.pem", "sslkey=/key.pem",
		"TimeZone=Asia/Shanghai", "connect_timeout=3",
	} {
		if !strings.Contains(got, part) {
			t.Fatalf("dsn %q must contain %q", got, part)
		}
	}
}

// TestDSNValuesSurviveParsing proves a value with whitespace, a quote or a
// backslash reaches pgx unchanged. pgx reads an unquoted value up to the next
// whitespace and unescapes backslashes, so a password or a certificate path
// containing either would fail to parse or come back altered.
func TestDSNValuesSurviveParsing(t *testing.T) {
	c := Config{
		Host: "h", Port: "5432", User: "u", SSLMode: "disable",
		Password: "p ss 'x\\y=z",
		DB:       "my db",
	}
	parsed, err := pgx.ParseConfig(c.DSN())
	if err != nil {
		t.Fatalf("parse %q: %v", c.DSN(), err)
	}
	if parsed.Password != c.Password || parsed.Database != c.DB {
		t.Fatalf("password=%q database=%q, want %q and %q", parsed.Password, parsed.Database, c.Password, c.DB)
	}
}

// TestBuildValidation proves the required-address rule: with neither host nor
// service-name the binding fails instead of producing an empty-DSN dialector.
func TestBuildValidation(t *testing.T) {
	if err := (Config{User: "u", Password: "p", DB: "test"}).Validate(); err == nil {
		t.Fatal("Validate must require host or service-name")
	}
}

// TestDSNConnectTimeoutSubSecond proves sub-second connectTimeout rounds up to
// 1s instead of truncating to 0 (which pgx reads as "no timeout").
func TestDSNConnectTimeoutSubSecond(t *testing.T) {
	c := Config{Host: "h", Port: "5432", User: "u", Password: "p", DB: "d", SSLMode: "disable"}
	c.ConnectTimeout = 500 * time.Millisecond
	if got := c.DSN(); !strings.Contains(got, "connect_timeout=1") {
		t.Fatalf("dsn %q must round 500ms up to connect_timeout=1", got)
	}
	c.ConnectTimeout = 2500 * time.Millisecond
	if got := c.DSN(); !strings.Contains(got, "connect_timeout=3") {
		t.Fatalf("dsn %q must round 2500ms up to connect_timeout=3", got)
	}
}

// TestValidateTLSConflict proves tls.enabled with sslmode=disable, or with the
// ssl* certificate keys, fails at bind time instead of silently dialing
// plaintext or mixing two certificate sources.
func TestValidateTLSConflict(t *testing.T) {
	c := Config{Host: "h", Port: "5432", User: "u", Password: "p", DB: "d", SSLMode: "disable"}
	c.TLS.Enabled = true
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "sslmode=disable") {
		t.Fatalf("tls.enabled + sslmode=disable must fail loudly, got %v", err)
	}
	c = Config{Host: "h", Port: "5432", User: "u", Password: "p", DB: "d", SSLMode: "require", SSLRootCert: "/ca.pem"}
	c.TLS.Enabled = true
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "sslrootcert") {
		t.Fatalf("tls.enabled + sslrootcert must fail loudly, got %v", err)
	}
	// The two certificate key sets conflict even while tls.enabled is off:
	// the tls.* material would sit inert beside the ssl* material instead of
	// being rejected.
	c = Config{Host: "h", Port: "5432", User: "u", Password: "p", DB: "d", SSLMode: "require", SSLRootCert: "/ca.pem"}
	c.TLS.CAFile = "/tls-ca.pem"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "tls.ca-file") {
		t.Fatalf("tls.ca-file + sslrootcert must fail loudly, got %v", err)
	}
	// A single key set is fine even when it is the inert one.
	c = Config{Host: "h", Port: "5432", User: "u", Password: "p", DB: "d", SSLMode: "require"}
	c.TLS.CAFile = "/tls-ca.pem"
	if err := c.Validate(); err != nil {
		t.Fatalf("tls.ca-file alone must pass, got %v", err)
	}
}
