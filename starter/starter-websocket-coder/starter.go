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

// Package StarterWebSocketCoder contributes the coder/websocket implementation
// of the framework-neutral WebSocket upgrade capability
// (go-spring.org/cloud/websocket).
package StarterWebSocketCoder

import (
	"github.com/coder/websocket"
	capws "go-spring.org/cloud/websocket"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Component declares what this starter contributes. The websocket family
	// prefix is shared between backends, so the claim names coder.
	starter.Component("websocket-coder",
		starter.Kind("websocket"),
		starter.Claims("${spring.websocket}", "coder"),
		starter.Config[Config](),
	)
	// Register one upgrader per ${spring.websocket} entry whose backend is
	// coder. conf.BindByBackend scans the instances table first and binds ONLY
	// the claimed subtrees, so another backend's entry is never validated
	// against this backend's schema. Each instance gets two beans under the
	// same name: the neutral capability (business code injects this) and the
	// raw *websocket.AcceptOptions (the escape hatch for coder-specific
	// tuning).
	//
	// Unlike gorilla/websocket, coder/websocket has no Upgrader object: the
	// server upgrade is the free function websocket.Accept(w, r, *AcceptOptions).
	// The adapter below closes that gap.
	gs.Module(gs.OnProperty("spring.websocket"), func(r gs.BeanProvider, p flatten.Storage) error {
		claimed, err := conf.BindByBackend[Config](p, "${spring.websocket}", "coder")
		if err != nil {
			return err
		}
		for name, c := range claimed {
			r.Provide(NewAcceptOptions, gs.ValueArg(c)).Name(name).Caller(1)
			r.Provide(func(raw *websocket.AcceptOptions) capws.Upgrader {
				return newUpgrader(raw)
			}, gs.IndexArg(0, gs.TagArg(name))).Name(name).Caller(1)
		}
		return nil
	})
}

// Config tunes the *websocket.AcceptOptions. It carries no server address on
// purpose: the options are used to upgrade requests on an existing HTTP
// server, which owns the listening address and timeouts.
type Config struct {
	// Backend names this instance's implementation; only backend=coder entries
	// are claimed by this starter.
	Backend string `value:"${backend}" expr:"$ == 'coder'"`

	Subprotocols         []string `value:"${subprotocols:=}"`
	InsecureSkipVerify   bool     `value:"${insecure-skip-verify:=false}"`
	OriginPatterns       []string `value:"${origin-patterns:=}"`
	CompressionMode      int      `value:"${compression-mode:=0}"`
	CompressionThreshold int      `value:"${compression-threshold:=0}"`
}

// NewAcceptOptions builds a *websocket.AcceptOptions from the instance's
// configuration.
func NewAcceptOptions(cfg Config) *websocket.AcceptOptions {
	return &websocket.AcceptOptions{
		Subprotocols:         cfg.Subprotocols,
		InsecureSkipVerify:   cfg.InsecureSkipVerify,
		OriginPatterns:       cfg.OriginPatterns,
		CompressionMode:      websocket.CompressionMode(cfg.CompressionMode),
		CompressionThreshold: cfg.CompressionThreshold,
	}
}
