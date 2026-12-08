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
	"strings"
	"time"

	"go-spring.org/stdlib/errutil"
)

const defaultBackendTimeout = 5 * time.Second

// BackendConfig carries the connection and addressing parameters supplied by
// the browser for a single Get or Put operation. Credentials stay in memory per
// request and are never persisted by gs-console.
type BackendConfig struct {
	Kind      string `json:"kind"`
	AppName   string `json:"appName"`
	Target    string `json:"target"`
	Dir       string `json:"dir"`
	Endpoints string `json:"endpoints"`
	Server    string `json:"server"`
	Namespace string `json:"namespace"`
	Group     string `json:"group"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	Timeout   string `json:"timeout"`
}

// ResolveAddress returns the explicit target when set, or derives the default
// address for (cfg.Kind, root).
func (cfg BackendConfig) ResolveAddress(root string) (string, error) {
	if t := strings.TrimSpace(cfg.Target); t != "" {
		if _, ok := lookupRoot(root); !ok {
			return "", errutil.Explain(nil, "unknown governance root %q", root)
		}
		return t, nil
	}
	return DefaultAddress(cfg.Kind, strings.TrimSpace(cfg.AppName), strings.TrimSpace(cfg.Dir), root)
}

// parseTimeout returns cfg.Timeout parsed as a positive duration, defaulting to
// defaultBackendTimeout when empty.
func (cfg BackendConfig) parseTimeout() (time.Duration, error) {
	raw := strings.TrimSpace(cfg.Timeout)
	if raw == "" {
		return defaultBackendTimeout, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, errutil.Explain(err, "invalid timeout %q (want positive duration such as 5s)", raw)
	}
	return d, nil
}

// ReadResult is the response of a backend Get.
type ReadResult struct {
	Address string `json:"address"`
	Found   bool   `json:"found"`
	Content string `json:"content"`
	Version string `json:"version"`
}

// PublishResult is the response of a backend Put.
type PublishResult struct {
	Address string `json:"address"`
	Version string `json:"version"`
}

// Publisher reads and writes one governance root's raw document to a configured
// backend. It is the single seam shared by the HTTP API and its unit tests.
type Publisher interface {
	Get(ctx context.Context, root string, cfg BackendConfig) (ReadResult, error)
	Put(ctx context.Context, root string, cfg BackendConfig, content []byte) (PublishResult, error)
}

// Dispatcher routes Get and Put to the backend selected by BackendConfig.Kind.
type Dispatcher struct {
	backends map[string]Publisher
}

// NewDispatcher builds the default Dispatcher wired with file, etcd, and nacos.
func NewDispatcher() *Dispatcher {
	return &Dispatcher{
		backends: map[string]Publisher{
			"file":  filePublisher{},
			"etcd":  etcdPublisher{},
			"nacos": nacosPublisher{},
		},
	}
}

func (d *Dispatcher) pick(kind string) (Publisher, error) {
	b, ok := d.backends[kind]
	if !ok {
		return nil, errutil.Explain(nil, "unsupported backend %q (want file|etcd|nacos)", kind)
	}
	return b, nil
}

func (d *Dispatcher) Get(ctx context.Context, root string, cfg BackendConfig) (ReadResult, error) {
	b, err := d.pick(cfg.Kind)
	if err != nil {
		return ReadResult{}, err
	}
	return b.Get(ctx, root, cfg)
}

func (d *Dispatcher) Put(ctx context.Context, root string, cfg BackendConfig, content []byte) (PublishResult, error) {
	b, err := d.pick(cfg.Kind)
	if err != nil {
		return PublishResult{}, err
	}
	return b.Put(ctx, root, cfg, content)
}

// splitAddrs splits a comma-separated address list, trimming whitespace and
// skipping empty entries.
func splitAddrs(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}
