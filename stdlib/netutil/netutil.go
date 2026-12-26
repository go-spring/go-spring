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

// Package netutil provides small network helpers. [LocalIPv4] returns the
// first non-loopback IPv4 address of the local machine, cached after the
// first call; [RedactURL] masks credentials in connection URLs for safe
// logging.
package netutil

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

var localIPv4Str = "0.0.0.0"
var localIPv4Once = new(sync.Once)

// LocalIPv4 returns the first non-loopback IPv4 address of the local machine.
//
// The result is cached after the first call using sync.Once, so subsequent
// calls are fast. If no non-loopback IPv4 address is found, "0.0.0.0" is returned.
//
// Note:
//   - Only IPv4 addresses are considered; IPv6 addresses are ignored.
//   - The result does not update if the network interfaces change after the first call.
func LocalIPv4() string {
	localIPv4Once.Do(func() {
		if ias, err := net.InterfaceAddrs(); err == nil {
			for _, address := range ias {
				if ipNet, ok := address.(*net.IPNet); ok && !ipNet.IP.IsLoopback() {
					if ipNet.IP.To4() != nil {
						localIPv4Str = ipNet.IP.String()
						return
					}
				}
			}
		}
	})
	return localIPv4Str
}

// SplitHostPort splits a "host:port" address into its parts, requiring both
// the host and the port to be present and the port to be numeric. The split
// is delegated to net.SplitHostPort, so bracketed IPv6 literals
// ("[::1]:8848") parse correctly.
//
// It returns the port as uint64 — the shape most SDK server-config structs
// (nacos, dubbo, trpc) consume. Callers that need a narrower type range-check
// the value themselves.
func SplitHostPort(addr string) (string, uint64, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, fmt.Errorf("address %q must be host:port: %w", addr, err)
	}
	if host == "" || portStr == "" {
		return "", 0, fmt.Errorf("address %q must be host:port: %w", addr, errors.New("missing host or port"))
	}
	port, err := strconv.ParseUint(portStr, 10, 64)
	if err != nil {
		return "", 0, fmt.Errorf("address %q has a non-numeric port: %w", addr, err)
	}
	return host, port, nil
}

// IsLoopback reports whether addr binds only to a loopback interface. An
// empty or wildcard host (":9981", "0.0.0.0:9981") is treated as
// non-loopback, since such listeners accept off-host traffic.
func IsLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return host == "localhost"
}

// RedactURL masks credentials in a connection URL so the value can appear in
// logs, error text and governance labels. A password in the URL's userinfo is
// replaced with "xxxxx" (the [url.URL.Redacted] form), and the values of
// credential-bearing query parameters are masked. A comma-separated URL list,
// such as NATS server URLs, is redacted entry by entry. A malformed value
// becomes "(invalid url)" rather than being echoed.
func RedactURL(raw string) string {
	if raw == "" {
		return raw
	}
	parts := strings.Split(raw, ",")
	for i, part := range parts {
		parts[i] = redactURLPart(strings.TrimSpace(part))
	}
	return strings.Join(parts, ",")
}

func redactURLPart(raw string) string {
	if raw == "" {
		return raw
	}
	u, err := url.Parse(raw)
	prefixed := false
	if err != nil {
		if strings.Contains(raw, "://") {
			return "(invalid url)"
		}
	} else if u.Scheme != "" && (u.Host != "" || strings.Contains(raw, "://")) {
		// A normal absolute URL.
	} else {
		u = nil
	}
	if u == nil {
		// Parse plainly "host:port" and scheme-less "user:pass@host" values
		// under a placeholder scheme.
		pu, perr := url.Parse("x://" + raw)
		if perr != nil || pu.Host == "" {
			return "(invalid url)"
		}
		u, prefixed = pu, true
	}
	u.RawQuery = redactQuery(u.RawQuery)
	out := u.Redacted()
	if prefixed {
		out = strings.TrimPrefix(out, "x://")
	}
	return out
}

func redactQuery(raw string) string {
	if raw == "" {
		return raw
	}
	parts := strings.Split(raw, "&")
	changed := false
	for i, kv := range parts {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || !isSecretQueryKey(k) {
			continue
		}
		parts[i] = k + "=xxxxx"
		changed = true
	}
	if !changed {
		return raw
	}
	return strings.Join(parts, "&")
}

func isSecretQueryKey(key string) bool {
	switch strings.ToLower(key) {
	case "password", "passwd", "pwd", "secret", "token", "access_token",
		"api_key", "apikey", "access_key", "secret_key", "client_secret":
		return true
	}
	return false
}

// RedactURLInError replaces occurrences of raw in err's message with its
// redacted form. A comma-separated URL list is also replaced part by part, so
// an error that echoes a single server URL is covered. Errors that do not
// mention raw are returned unchanged; when a replacement happens the returned
// error is a plain message without the original chain.
func RedactURLInError(err error, raw string) error {
	if err == nil || raw == "" {
		return err
	}
	msg := err.Error()
	out := strings.ReplaceAll(msg, raw, RedactURL(raw))
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = strings.ReplaceAll(out, part, RedactURL(part))
		}
	}
	if out == msg {
		return err
	}
	return errors.New(out)
}
