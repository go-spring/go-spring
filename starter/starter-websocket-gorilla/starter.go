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

// Package StarterWebSocketGorilla contributes the gorilla/websocket implementation of
// the framework-neutral WebSocket upgrade capability
// (go-spring.org/cloud/websocket).
package StarterWebSocketGorilla

import (
	"net/http"
	"slices"
	"time"

	"github.com/gorilla/websocket"
	capws "go-spring.org/cloud/websocket"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes. The websocket family
	// prefix is shared between backends, so the claim names gorilla.
	starter.Component("websocket-gorilla",
		starter.Kind("websocket"),
		starter.Claims("${spring.websocket}", "gorilla"),
		starter.Config[Config](),
	)
	// Register one upgrader per ${spring.websocket} entry whose backend is
	// gorilla. conf.BindByBackend scans the instances table first and binds
	// ONLY the claimed subtrees, so another backend's entry is never validated
	// against this backend's schema. Each instance gets two beans under the
	// same name: the neutral capability (business code injects this) and the
	// raw *websocket.Upgrader (the escape hatch for gorilla-specific tuning).
	//
	// This starter provides the upgrade capability only; it does not own an
	// HTTP server or a listening port. Mount your WebSocket routes on
	// whatever HTTP server the application already runs.
	gs.Module(gs.OnProperty("spring.websocket"), func(r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.websocket}", "gorilla")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(NewUpgrader, gs.ValueArg(c)).Name(name).Caller(1)
			r.Provide(func(raw *websocket.Upgrader) capws.Upgrader {
				return newUpgrader(raw)
			}, gs.IndexArg(0, gs.TagArg(name))).Name(name).Caller(1)
		}
		return nil
	})
}

// Config tunes the *websocket.Upgrader. It carries no server address on
// purpose: the upgrader is mounted onto an existing HTTP server, which owns
// the listening address and timeouts.
type Config struct {
	// Backend names this instance's implementation; only backend=gorilla
	// entries are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'gorilla'"`

	HandshakeTimeout  time.Duration `value:"${handshake-timeout:=10s}"`
	ReadBufferSize    int           `value:"${read-buffer-size:=1024}"`
	WriteBufferSize   int           `value:"${write-buffer-size:=1024}"`
	EnableCompression bool          `value:"${enable-compression:=false}"`

	// Subprotocols lists the server's supported subprotocols in order of
	// preference. During the handshake the first match against the client's
	// requested protocols is negotiated; if none match, no subprotocol is
	// selected. Empty leaves the negotiation to the caller's code.
	Subprotocols []string `value:"${subprotocols:=}"`

	// AllowedOrigins is an explicit allowlist matched against the request's
	// Origin header. Empty keeps gorilla's default same-origin policy; a single
	// "*" entry accepts any origin (use with care).
	AllowedOrigins []string `value:"${allowed-origins:=}"`
}

// NewUpgrader builds a *websocket.Upgrader from the instance's configuration.
func NewUpgrader(cfg Config) *websocket.Upgrader {
	u := &websocket.Upgrader{
		HandshakeTimeout:  cfg.HandshakeTimeout,
		ReadBufferSize:    cfg.ReadBufferSize,
		WriteBufferSize:   cfg.WriteBufferSize,
		EnableCompression: cfg.EnableCompression,
		Subprotocols:      cfg.Subprotocols,
	}
	if len(cfg.AllowedOrigins) > 0 {
		allowed := cfg.AllowedOrigins
		u.CheckOrigin = func(r *http.Request) bool {
			if slices.Contains(allowed, "*") {
				return true
			}
			return slices.Contains(allowed, r.Header.Get("Origin"))
		}
	}
	return u
}
