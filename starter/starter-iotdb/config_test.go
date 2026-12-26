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

package StarterIoTDB

import (
	"testing"
	"time"

	"go-spring.org/cloud/governance/dataplane/outbound/connpool"
	"go-spring.org/cloud/security"
)

func validConfig() Config {
	return Config{
		Model:           ModelTable,
		Host:            "127.0.0.1",
		Port:            6667,
		Username:        "root",
		Password:        "root",
		FetchSize:       1024,
		ConnectRetryMax: 3,
		PingTimeout:     time.Second,
		Pool: PoolSettings{
			Settings:          connpool.Settings{MaxActive: 10},
			ConnectionTimeout: time.Second,
			WaitTimeout:       time.Second,
		},
	}
}

func TestConfigValidate(t *testing.T) {
	tests := []struct {
		name      string
		mutate    func(*Config)
		wantError bool
	}{
		{name: "table standalone"},
		{
			name: "tree with node urls",
			mutate: func(c *Config) {
				c.Model = ModelTree
				c.Host = ""
				c.NodeURLs = []string{"127.0.0.1:6667", "[::1]:6667"}
			},
		},
		{
			name: "unknown model",
			mutate: func(c *Config) {
				c.Model = "graph"
			},
			wantError: true,
		},
		{
			name: "no address",
			mutate: func(c *Config) {
				c.Host = ""
			},
			wantError: true,
		},
		{
			name: "service name address",
			mutate: func(c *Config) {
				c.Host = ""
				c.ServiceName = "iotdb-cluster"
				c.Discovery = "default"
			},
		},
		{
			name: "service name with fixed host",
			mutate: func(c *Config) {
				c.ServiceName = "iotdb-cluster"
				c.Discovery = "default"
			},
		},
		{
			name: "host and node urls",
			mutate: func(c *Config) {
				c.NodeURLs = []string{"127.0.0.1:6667"}
			},
			wantError: true,
		},
		{
			name: "host contains a port",
			mutate: func(c *Config) {
				c.Host = "127.0.0.1:6667"
			},
			wantError: true,
		},
		{
			name: "port out of range",
			mutate: func(c *Config) {
				c.Port = 70000
			},
			wantError: true,
		},
		{
			name: "node url without port",
			mutate: func(c *Config) {
				c.Host = ""
				c.NodeURLs = []string{"127.0.0.1"}
			},
			wantError: true,
		},
		{
			name: "node url without host",
			mutate: func(c *Config) {
				c.Host = ""
				c.NodeURLs = []string{":6667"}
			},
			wantError: true,
		},
		{
			name: "node url port not numeric",
			mutate: func(c *Config) {
				c.Host = ""
				c.NodeURLs = []string{"127.0.0.1:abc"}
			},
			wantError: true,
		},
		{
			name: "node url port out of range",
			mutate: func(c *Config) {
				c.Host = ""
				c.NodeURLs = []string{"127.0.0.1:70000"}
			},
			wantError: true,
		},
		{
			name: "node url port zero",
			mutate: func(c *Config) {
				c.Host = ""
				c.NodeURLs = []string{"127.0.0.1:0"}
			},
			wantError: true,
		},
		{
			name: "username without password",
			mutate: func(c *Config) {
				c.Password = ""
			},
			wantError: true,
		},
		{
			name: "fetch size zero",
			mutate: func(c *Config) {
				c.FetchSize = 0
			},
			wantError: true,
		},
		{
			name: "connect retry zero",
			mutate: func(c *Config) {
				c.ConnectRetryMax = 0
			},
			wantError: true,
		},
		{
			name: "fetch size too large",
			mutate: func(c *Config) {
				c.FetchSize = 1 << 31
			},
			wantError: true,
		},
		{
			name: "ping timeout zero",
			mutate: func(c *Config) {
				c.PingTimeout = 0
			},
			wantError: true,
		},
		{
			name: "pool max active zero",
			mutate: func(c *Config) {
				c.Pool.MaxActive = 0
			},
			wantError: true,
		},
		{
			name: "port zero with node urls",
			mutate: func(c *Config) {
				c.Host = ""
				c.Port = 0
				c.NodeURLs = []string{"127.0.0.1:6667"}
			},
		},
		{
			name: "port zero with host",
			mutate: func(c *Config) {
				c.Port = 0
			},
			wantError: true,
		},
		{
			name: "pool connection timeout zero",
			mutate: func(c *Config) {
				c.Pool.ConnectionTimeout = 0
			},
			wantError: true,
		},
		{
			name: "pool wait timeout zero",
			mutate: func(c *Config) {
				c.Pool.WaitTimeout = 0
			},
			wantError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := validConfig()
			if tc.mutate != nil {
				tc.mutate(&c)
			}
			err := c.Validate()
			if (err != nil) != tc.wantError {
				t.Fatalf("error=%v, wantError=%v", err, tc.wantError)
			}
		})
	}
}

func TestPoolConfig(t *testing.T) {
	c := validConfig()
	c.Database = "iotdb_test"
	c.FetchSize = 2048
	c.TimeZone = "UTC"
	c.ConnectRetryMax = 5
	pc, err := poolConfig(c)
	if err != nil {
		t.Fatalf("poolConfig returned error: %v", err)
	}
	if pc.Host != "127.0.0.1" || pc.Port != "6667" {
		t.Fatalf("pool address=%s:%s, want 127.0.0.1:6667", pc.Host, pc.Port)
	}
	if pc.UserName != "root" || pc.Password != "root" {
		t.Fatalf("credentials were not copied")
	}
	if pc.FetchSize != 2048 || pc.TimeZone != "UTC" || pc.ConnectRetryMax != 5 || pc.Database != "iotdb_test" {
		t.Fatalf("session settings were not copied: %+v", pc)
	}
	if pc.TLSConfig != nil {
		t.Fatal("TLSConfig is non-nil with TLS disabled")
	}

	c = validConfig()
	c.Host = ""
	c.NodeURLs = []string{"node1:6667", "node2:6667"}
	pc, err = poolConfig(c)
	if err != nil {
		t.Fatalf("poolConfig returned error: %v", err)
	}
	if pc.Host != "" || pc.Port != "" {
		t.Fatalf("cluster config also set host=%q port=%q", pc.Host, pc.Port)
	}
	if len(pc.NodeUrls) != 2 || pc.NodeUrls[0] != "node1:6667" {
		t.Fatalf("node urls=%v", pc.NodeUrls)
	}

	c = validConfig()
	c.TLS = security.TLSConfig{Enabled: true}
	pc, err = poolConfig(c)
	if err != nil {
		t.Fatalf("poolConfig returned error: %v", err)
	}
	if pc.TLSConfig == nil {
		t.Fatal("TLSConfig is nil with TLS enabled")
	}

	c.TLS.CAFile = "does-not-exist.pem"
	if _, err := poolConfig(c); err == nil {
		t.Fatal("poolConfig returned nil error for a missing CA file")
	}
}

func TestServiceAddress(t *testing.T) {
	c := validConfig()
	if got := serviceAddress(c); got != "127.0.0.1:6667" {
		t.Fatalf("serviceAddress=%q", got)
	}
	c.Host = ""
	c.NodeURLs = []string{"node1:6667", "node2:6667"}
	if got := serviceAddress(c); got != "node1:6667" {
		t.Fatalf("serviceAddress=%q", got)
	}
}

func TestDurationToMillis(t *testing.T) {
	if got := durationToMillis(time.Second); got != 1000 {
		t.Fatalf("durationToMillis(1s)=%d", got)
	}
	if got := durationToMillis(time.Microsecond); got != 1 {
		t.Fatalf("durationToMillis(1us)=%d", got)
	}
}
