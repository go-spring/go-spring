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

// Package main is starter-gateway's example: config-driven proxying and
// filtering, plus the framework capabilities every starter composes the same
// way (actuator health on :9370, OTel always on with stdout traces and
// Prometheus metrics).
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"

	"go-spring.org/cloud/smoke"
	"go-spring.org/cloud/smoke/telemetry"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	gateway "go-spring.org/starter-gateway"
	"go-spring.org/starter-gateway/luafilter"
	_ "go-spring.org/starter-otel"
	"go-spring.org/stdlib/goutil"
)

const backendAddr = "127.0.0.1:19000"

func init() {
	// The Lua filter is a plain library: the app builds it from a script and
	// exports it as the FilterWrapper bean the "admin" route names in
	// filters=lua(guard). Destroy closes the filter's Lua VMs on shutdown.
	gs.Provide(func(ctx context.Context) (*luafilter.Filter, error) {
		return luafilter.New(ctx, "./scripts/guard.lua")
	}, gs.IndexArg(0, gs.ContextArg())).As[gateway.FilterWrapper]().Name("guard").Destroy((*luafilter.Filter).Close)
}

func main() {
	startBackend()

	smoke.Run(runTest)
}

// startBackend runs a tiny HTTP upstream that reports the path it received and
// the X-From header, then serves asynchronously.
func startBackend() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "path=%s from=%s", r.URL.Path, r.Header.Get("X-From"))
	})
	ln, err := net.Listen("tcp", backendAddr)
	if err != nil {
		smoke.Fail("backend listen: %v", err)
	}
	goutil.Go(log.RootFields(), func(ctx context.Context) { _ = http.Serve(ln, mux) }, goutil.InheritCancel)
}

func runTest(ctx context.Context, ts *struct {
	GatewayAddr  string `value:"${spring.gateway.server.addr}"`
	ActuatorAddr string `value:"${spring.actuator.addr}"`
}) {
	gatewayRoutes("http://" + ts.GatewayAddr)
	health("http://" + ts.ActuatorAddr)
	observability("http://" + ts.ActuatorAddr)
}

func gatewayRoutes(gatewayBase string) {
	// Route under /api/** strips /api and injects X-From before forwarding.
	resp := do(gatewayBase, http.MethodGet, "/api/echo")
	if resp.Status != http.StatusOK || resp.Body != "path=/echo from=gw" {
		smoke.Fail("api route: status=%d body=%q", resp.Status, resp.Body)
	}

	// Unmatched path gets a clean 404 from the gateway itself.
	if resp = do(gatewayBase, http.MethodGet, "/nope"); resp.Status != http.StatusNotFound {
		smoke.Fail("unmatched route: expected 404, got %d", resp.Status)
	}
	// The "admin" route runs the "guard" Lua filter first. Without the token the
	// script denies the request, which never reaches the upstream; with it the
	// request is proxied and carries the header the script set.
	if resp = do(gatewayBase, http.MethodGet, "/admin"); resp.Status != http.StatusForbidden || resp.Body != "forbidden: bad token" {
		smoke.Fail("admin without token: status=%d body=%q", resp.Status, resp.Body)
	}
	req, _ := http.NewRequest(http.MethodGet, gatewayBase+"/admin", nil)
	req.Header.Set("X-Token", "sesame")
	if resp = smoke.Do(req); resp.Status != http.StatusOK || resp.Body != "path=/admin from=" ||
		resp.Header.Get("X-Lua-Filter") != "guard" {
		smoke.Fail("admin with token: status=%d hdr=%q body=%q", resp.Status, resp.Header.Get("X-Lua-Filter"), resp.Body)
	}
	fmt.Println("gateway: /api/** routed (prefix stripped, X-From injected), /nope 404 and /admin guarded by the lua filter OK")
}

func health(actuatorBase string) {
	smoke.Get(actuatorBase + "/readyz").AssertStatus(http.StatusOK)
	smoke.Get(actuatorBase + "/health").AssertStatus(http.StatusOK)
	fmt.Println("health: actuator probes UP on :9370")
}

func observability(actuatorBase string) {
	if err := telemetry.Verify(actuatorBase+"/metrics", "go_goroutine_count", "gateway-example"); err != nil {
		smoke.Fail("%v", err)
	}
}

// do sends a body-less request to the gateway and returns its answer.
func do(gatewayBase, method, path string) smoke.Resp {
	req, _ := http.NewRequest(method, gatewayBase+path, nil)
	return smoke.Do(req)
}
