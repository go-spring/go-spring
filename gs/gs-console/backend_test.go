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
	"context"
	"path/filepath"
	"testing"
	"time"

	"go-spring.org/cloud/governance/capability/source"
)

func TestDefaultAddress(t *testing.T) {
	addr, err := DefaultAddress("etcd", "order", "", "timeoutretry")
	if err != nil {
		t.Fatalf("etcd default address failed: %v", err)
	}
	if addr != "/order/governance/timeoutretry.yaml" {
		t.Fatalf("got %q, want /order/governance/timeoutretry.yaml", addr)
	}

	addr, err = DefaultAddress("nacos", "order", "", "fault")
	if err != nil {
		t.Fatalf("nacos default address failed: %v", err)
	}
	if addr != "order-governance-fault.yaml" {
		t.Fatalf("got %q, want order-governance-fault.yaml", addr)
	}

	addr, err = DefaultAddress("file", "", "/tmp/gov", "ratelimit")
	if err != nil {
		t.Fatalf("file default address failed: %v", err)
	}
	want := filepath.Join("/tmp/gov", "ratelimit.yaml")
	if addr != want {
		t.Fatalf("got %q, want %q", addr, want)
	}

	if _, err = DefaultAddress("etcd", "", "", "loadbalance"); err == nil {
		t.Fatal("expected error when app-name is empty for etcd")
	}
	if _, err = DefaultAddress("nacos", "", "", "loadbalance"); err == nil {
		t.Fatal("expected error when app-name is empty for nacos")
	}
	if _, err = DefaultAddress("file", "", "", "loadbalance"); err == nil {
		t.Fatal("expected error when dir is empty for file")
	}
	if _, err = DefaultAddress("consul", "order", "", "loadbalance"); err == nil {
		t.Fatal("expected error for unsupported backend")
	}
	if _, err = DefaultAddress("etcd", "order", "", "bogus"); err == nil {
		t.Fatal("expected error for unknown root")
	}
}

func TestBackendConfig_ResolveAddressOverride(t *testing.T) {
	cfg := BackendConfig{
		Kind:   "etcd",
		Target: "/custom/path/lb.yaml",
	}
	addr, err := cfg.ResolveAddress("loadbalance")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if addr != "/custom/path/lb.yaml" {
		t.Fatalf("got %q, want /custom/path/lb.yaml", addr)
	}
}

func TestFilePublisher_RoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "rules")
	cfg := BackendConfig{Kind: "file", Dir: dir}
	pub := filePublisher{}
	ctx := context.Background()

	got, err := pub.Get(ctx, "loadbalance", cfg)
	if err != nil {
		t.Fatalf("Get missing file failed: %v", err)
	}
	if got.Found {
		t.Fatal("expected Found=false for absent file")
	}

	payload := []byte("balancer: least_conn\n")
	res, err := pub.Put(ctx, "loadbalance", cfg, payload)
	if err != nil {
		t.Fatalf("Put failed: %v", err)
	}
	wantVer := source.ContentVersion(payload)
	if res.Version != wantVer {
		t.Fatalf("version mismatch: got %q, want %q", res.Version, wantVer)
	}

	got, err = pub.Get(ctx, "loadbalance", cfg)
	if err != nil {
		t.Fatalf("Get after Put failed: %v", err)
	}
	if !got.Found || got.Content != string(payload) || got.Version != wantVer {
		t.Fatalf("unexpected Get result: %+v", got)
	}
}

func TestDispatcher_UnknownKind(t *testing.T) {
	d := NewDispatcher()
	if _, err := d.Get(context.Background(), "loadbalance", BackendConfig{Kind: "unknown"}); err == nil {
		t.Fatal("expected error for unknown backend kind on Get")
	}
	if _, err := d.Put(context.Background(), "loadbalance", BackendConfig{Kind: "unknown"}, nil); err == nil {
		t.Fatal("expected error for unknown backend kind on Put")
	}
}

func TestHelpers(t *testing.T) {
	addrs := splitAddrs(" 127.0.0.1:2379 , , 127.0.0.2:2379 ")
	if len(addrs) != 2 || addrs[0] != "127.0.0.1:2379" || addrs[1] != "127.0.0.2:2379" {
		t.Fatalf("unexpected splitAddrs: %#v", addrs)
	}

	if got := nacosConfigType("app-governance-fault.yaml"); got != "yaml" {
		t.Fatalf("got %q, want yaml", got)
	}
	if got := nacosConfigType("app.properties"); got != "properties" {
		t.Fatalf("got %q, want properties", got)
	}

	d, err := (BackendConfig{}).parseTimeout()
	if err != nil || d != defaultBackendTimeout {
		t.Fatalf("default timeout got (%v, %v)", d, err)
	}
	d, err = (BackendConfig{Timeout: "2s"}).parseTimeout()
	if err != nil || d != 2*time.Second {
		t.Fatalf("explicit timeout got (%v, %v)", d, err)
	}
	if _, err = (BackendConfig{Timeout: "-1s"}).parseTimeout(); err == nil {
		t.Fatal("expected error on negative timeout")
	}
}
