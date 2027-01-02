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

// Package main is starter-gorm-postgresql's discovery example: the client resolves
// its address through a discovery backend instead of a configured host, and
// follows a backend address republish without a restart.
package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync/atomic"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/smoke"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
	_ "go-spring.org/starter-gorm-postgresql"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
	"gorm.io/gorm"
)

type Service struct {
	DB *gormcore.DB `autowire:"discovery"`
}

func main() {
	gs.Provide(&Service{})

	smoke.Run(runTest)
}

func runTest(ctx context.Context, ts *struct {
	Service *Service             `autowire:""`
	Disco   *switchableDiscovery `autowire:"default"`
}) {
	discoveryRoundTrip(ts.Service.DB.WithContext(ctx))
	discoverySwitch(ts.Disco, ts.Service.DB.WithContext(ctx))
}

// discoveryRoundTrip proves the discovery backend resolved postgres-cluster.
func discoveryRoundTrip(db *gorm.DB) {
	var version string
	if err := db.Raw("SELECT version()").Scan(&version).Error; err != nil {
		smoke.Fail("discovery query: %v", err)
	}
	if version == "" {
		smoke.Fail("discovery empty version")
	}
	fmt.Printf("discovery: postgres resolved via backend -> version=%s\n", version)
}

// discoverySwitch proves the running client follows the naming service: the
// discovery backend republishes the service's address (the emergency "switch the
// whole cluster" move) and the very next statement reaches the new endpoint,
// with no restart and no new client. The second endpoint is a local TCP proxy
// that forwards to the real PostgreSQL and counts connections, so the assertion
// is about WHERE the statement went — a failed switch would keep hitting the
// real pool and the proxy count would stay zero.
func discoverySwitch(disco *switchableDiscovery, db *gorm.DB) {
	const realEndpoint = "127.0.0.1:5432"

	proxyAddr, proxied, stop := startProxy(realEndpoint)
	defer stop()

	var one int
	if err := db.Raw("SELECT 1").Scan(&one).Error; err != nil {
		smoke.Fail("discovery switch baseline: %v", err)
	}
	if n := proxied.Load(); n != 0 {
		smoke.Fail("proxy hit before the switch: %d", n)
	}

	disco.set(discovery.Endpoint{Addr: proxyAddr, Healthy: true, Weight: 1})
	if err := db.Raw("SELECT 42").Scan(&one).Error; err != nil {
		smoke.Fail("discovery switch to proxy endpoint: %v", err)
	}
	if one != 42 {
		smoke.Fail("switched query returned %d", one)
	}
	if proxied.Load() == 0 {
		smoke.Fail("address republish not followed: statement still went to the old endpoint")
	}

	// A transaction on the republished endpoint: one connection, no retry.
	err := db.Transaction(func(tx *gorm.DB) error {
		var v int
		if err := tx.Raw("SELECT 7").Scan(&v).Error; err != nil {
			return err
		}
		if v != 7 {
			return errutil.Explain(nil, "tx SELECT 7 returned %d", v)
		}
		return nil
	})
	if err != nil {
		smoke.Fail("transaction on switched endpoint: %v", err)
	}

	disco.set(discovery.Endpoint{Addr: realEndpoint, Healthy: true, Weight: 1})
	before := proxied.Load()
	if err := db.Raw("SELECT 1").Scan(&one).Error; err != nil {
		smoke.Fail("discovery switch back: %v", err)
	}
	if n := proxied.Load(); n != before {
		smoke.Fail("switch back not followed: statement still went through the proxy")
	}
	fmt.Printf("discovery switch: endpoint republished %s -> %s -> %s, gorm followed live\n",
		realEndpoint, proxyAddr, realEndpoint)
}

// startProxy runs a TCP forwarder to target and counts accepted connections.
func startProxy(target string) (addr string, conns *atomic.Int64, stop func()) {
	ctx := log.RootFields()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		smoke.Fail("start proxy: %v", err)
	}
	conns = &atomic.Int64{}
	done := make(chan struct{})
	goutil.Go(ctx, func(ctx context.Context) {
		for {
			src, err := ln.Accept()
			if err != nil {
				close(done)
				return
			}
			conns.Add(1)
			goutil.Go(ctx, func(ctx context.Context) {
				defer src.Close()
				dst, err := net.Dial("tcp", target)
				if err != nil {
					return
				}
				defer dst.Close()
				goutil.Go(ctx, func(ctx context.Context) { _, _ = io.Copy(dst, src) }, goutil.InheritCancel)
				_, _ = io.Copy(src, dst)
			}, goutil.InheritCancel)
		}
	}, goutil.InheritCancel)
	return ln.Addr().String(), conns, func() {
		_ = ln.Close()
		<-done
	}
}
