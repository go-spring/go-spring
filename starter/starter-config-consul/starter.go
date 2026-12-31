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

// Package StarterConfigConsul integrates Consul KV as a remote configuration
// center for Go-Spring. Blank-importing this package registers a "consul"
// config provider that can be consumed via spring.config.import, together with
// the bridge that wires remote KV changes into the application-wide property
// refresh for live hot-reload.
package StarterConfigConsul

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/hashicorp/consul/api"
	"go-spring.org/cloud/actuator/refresh"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/conf/reader"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	StarterConsul "go-spring.org/starter-consul"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/netutil"
)

var starterTag = log.RegisterAppTag("config", "consul")

func init() {
	// Catalog entry for /components; the full parameter list stays in the
	// hand-written schema.json.
	starter.Component("config-consul",
		starter.Kind("config"),
		starter.ConfigSchema(&starter.Schema{
			Title:       "spring.config.import (consul)",
			Type:        "object",
			Description: "Remote config center behind spring.config.import=optional:consul:<host>:<port>/<kv-path>; no bound prefix.",
		}),
	)

	ctrl := newConsulCtrl()
	conf.RegisterProvider("consul", ctrl)
	gs.Provide(func() refresh.Reporter { return ctrl }).Name("configConsulRefreshReporter")
}

// consulClient is the slice of the Consul API surface this starter consumes. It
// exists so tests can fake the KV backend without a live Consul agent.
type consulClient interface {
	Get(ctx context.Context, key string, q *api.QueryOptions) (*api.KVPair, *api.QueryMeta, error)
}

// consulCtrl owns the full lifecycle of consul configuration: it loads KV
// entries through a client cache and watches for changes through its
// watchCore. The two sides keep separate mutexes, so the client cache never
// contends with watch registration.
type consulCtrl struct {
	watch    watchCore
	clientMu sync.Mutex
	clients  map[string]consulClient
}

func newConsulCtrl() *consulCtrl {
	return &consulCtrl{
		clients: map[string]consulClient{},
		watch:   newWatchCore(),
	}
}

// Reports implements refresh.Reporter: the source rows recorded by Load and
// updated by the change watcher.
func (c *consulCtrl) Reports() []refresh.Report { return c.watch.tracker.Reports() }

// Close stops the watch side and drops the client cache; it satisfies
// conf/provider.Provider. The next Load rebuilds both from scratch.
func (c *consulCtrl) Close() {
	c.watch.Close()

	c.clientMu.Lock()
	clients := c.clients
	c.clients = map[string]consulClient{}
	c.clientMu.Unlock()
	if len(clients) > 0 {
		log.Info(log.RootFields(), starterTag, "consul clients dropped")
	}
}

// settingsPrefix is the fixed property block for the consul config provider's
// connection settings (the shared [StarterConsul.Settings], bound flat).
const settingsPrefix = "spring.config.consul"

// configSource holds the parsed components of a consul provider source string.
// The connection settings live in the shared [StarterConsul.Settings] block;
// legacy sources map their URL fields onto it, while a source loaded with a
// [settingsPrefix] block in configuration binds the whole block (every field,
// including TLS) and takes only the KV path from the URL.
type configSource struct {
	StarterConsul.Settings
	kvPath  string
	format  string
	retryMs int
	// display is the redacted source string identifying the row in the
	// refresh report; set by Load.
	display string
}

// parseSource parses a provider source. The legacy form is
// <host>:<port>/<kv-path>?format=..&token=..&datacenter=..&scheme=..&retryMs=..
//
// When storage carries the [settingsPrefix] block, the part before `?` is the
// KV path alone and the connection Settings are bound from that block;
// explicit query values still override their settings field.
func parseSource(source string, storage flatten.Storage) (configSource, error) {
	pathPart, query, _ := strings.Cut(source, "?")
	q, err := url.ParseQuery(query)
	if err != nil {
		return configSource{}, errutil.Explain(netutil.RedactURLInError(err, source), "invalid consul source %q", netutil.RedactURL(source))
	}

	var cs configSource
	if storage != nil && storage.Exists(settingsPrefix) {
		if err := conf.Bind(storage, &cs.Settings, "${"+settingsPrefix+"}"); err != nil {
			return configSource{}, errutil.Explain(err, "bind consul settings %q failed", settingsPrefix)
		}
		kvPath, err := url.PathUnescape(strings.TrimPrefix(pathPart, "/"))
		if err != nil {
			return configSource{}, errutil.Explain(err, "invalid consul source %q", netutil.RedactURL(source))
		}
		if kvPath == "" {
			return configSource{}, errutil.Explain(nil, "missing kv path in %q", netutil.RedactURL(source))
		}
		cs.kvPath = kvPath
		if q.Has("scheme") {
			cs.Scheme = q.Get("scheme")
		}
		if q.Has("token") {
			cs.Token = q.Get("token")
		}
		if q.Has("datacenter") {
			cs.Datacenter = q.Get("datacenter")
		}
	} else {
		u, err := url.Parse("consul://" + source)
		if err != nil {
			return configSource{}, errutil.Explain(netutil.RedactURLInError(err, "consul://"+source), "invalid consul source %q", netutil.RedactURL(source))
		}
		if u.Host == "" {
			return configSource{}, errutil.Explain(nil, "missing consul server address in %q", netutil.RedactURL(source))
		}
		kvPath := strings.TrimPrefix(u.Path, "/")
		if kvPath == "" {
			return configSource{}, errutil.Explain(nil, "missing kv path in %q", netutil.RedactURL(source))
		}
		q = u.Query()
		cs.Address = u.Host
		cs.Scheme = q.Get("scheme")
		cs.kvPath = kvPath
		cs.Token = q.Get("token")
		cs.Datacenter = q.Get("datacenter")
	}
	if cs.Address == "" {
		return configSource{}, errutil.Explain(nil, "missing consul server address in %q", netutil.RedactURL(source))
	}
	if cs.Scheme == "" {
		cs.Scheme = "http"
	}
	cs.format = q.Get("format")
	if cs.format == "" {
		if ext := strings.TrimPrefix(filepath.Ext(cs.kvPath), "."); ext != "" {
			cs.format = ext
		} else {
			cs.format = "properties"
		}
	}
	cs.retryMs = 2000
	if v := q.Get("retryMs"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return configSource{}, errutil.Explain(nil, "invalid retryMs in %q", netutil.RedactURL(source))
		}
		cs.retryMs = n
	}
	return cs, nil
}

// clientKey builds a cache key for a client from its connection settings.
func clientKey(cs configSource) string {
	return fmt.Sprintf("%+v", cs.Settings)
}

// clientFor returns a cached KV handle for the source, creating one if
// necessary.
func (c *consulCtrl) clientFor(ctx context.Context, cs configSource) (consulClient, error) {
	key := clientKey(cs)

	c.clientMu.Lock()
	defer c.clientMu.Unlock()

	if cli, ok := c.clients[key]; ok {
		return cli, nil
	}

	raw, err := StarterConsul.New(cs.Settings)
	if err != nil {
		return nil, errutil.Explain(err, "create consul client for %s failed", cs.Address)
	}
	log.Info(ctx, starterTag, "create consul client success",
		log.String("address", cs.Address),
		log.String("kv_path", cs.kvPath),
		log.String("format", cs.format),
		log.String("datacenter", cs.Datacenter),
	)
	c.clients[key] = raw
	return raw, nil
}

// Load implements conf/provider.Provider. It fetches configuration content
// from a Consul KV path, parses it according to the declared format, and
// installs a blocking-query watcher that triggers an application property
// refresh on change.
func (c *consulCtrl) Load(ctx context.Context, optional bool, source string, storage flatten.Storage) (map[string]string, error) {
	display := netutil.RedactURL(source)
	cs, err := parseSource(source, storage)
	if err != nil {
		c.watch.tracker.Record(display, "", err)
		log.Error(ctx, starterTag, err, "parse consul source failed",
			log.String("source", display))
		return nil, err
	}
	cs.display = display

	log.Debug(ctx, starterTag, "loading consul config", func() []log.Field {
		return []log.Field{
			log.String("address", cs.Address),
			log.String("kv_path", cs.kvPath),
			log.String("format", cs.format),
			log.String("datacenter", cs.Datacenter),
		}
	})

	cli, err := c.clientFor(ctx, cs)
	if err != nil {
		c.watch.tracker.Record(display, "", err)
		log.Error(ctx, starterTag, err, "create consul client failed",
			log.String("address", cs.Address),
			log.String("kv_path", cs.kvPath),
			log.String("format", cs.format),
			log.String("datacenter", cs.Datacenter),
		)
		return nil, err
	}

	// Read first to learn the KV index, then install the watcher seeded with
	// it; the watcher's first query then resumes from that index and reports
	// any change since — including one that landed mid-read. Registering
	// regardless of the read's outcome keeps the "missing optional key is
	// still watched" behaviour.
	m, since, err := loadFromClient(ctx, cli, cs, optional)
	c.watch.tracker.Record(display, refresh.MapVersion(m), err)
	c.watch.registerWatch(cli, cs, optional, since)
	if err != nil {
		return nil, err
	}
	return m, nil
}

// loadFromClient reads the KV pair once, applies the optional/unset/empty rules,
// and parses it into flattened properties. It also returns the KV index the read
// observed (0 when unknown), which the caller seeds the watcher with so the
// watch resumes from exactly there.
func loadFromClient(ctx context.Context, cli consulClient, cs configSource, optional bool) (map[string]string, uint64, error) {
	pair, meta, err := cli.Get(ctx, cs.kvPath, &api.QueryOptions{Datacenter: cs.Datacenter})
	var since uint64
	if meta != nil {
		since = meta.LastIndex
	}
	if err != nil {
		if optional {
			log.Warn(ctx, starterTag, "skip optional config get kv failed",
				log.String("address", cs.Address),
				log.String("kv_path", cs.kvPath),
				log.String("format", cs.format),
				log.String("datacenter", cs.Datacenter),
				log.Err(err))
			return nil, since, nil
		}
		log.Error(ctx, starterTag, err, "get consul kv failed",
			log.String("address", cs.Address),
			log.String("kv_path", cs.kvPath),
			log.String("format", cs.format),
			log.String("datacenter", cs.Datacenter))
		return nil, since, errutil.Explain(err, "get consul kv %s failed", cs.kvPath)
	}
	if pair == nil {
		if optional {
			log.Warn(ctx, starterTag, "skip optional config kv not found",
				log.String("address", cs.Address),
				log.String("kv_path", cs.kvPath),
				log.String("format", cs.format),
				log.String("datacenter", cs.Datacenter))
			return nil, since, nil
		}
		err := errutil.Explain(nil, "consul kv %s not found", cs.kvPath)
		log.Error(ctx, starterTag, err, "consul kv not found",
			log.String("address", cs.Address),
			log.String("kv_path", cs.kvPath),
			log.String("format", cs.format),
			log.String("datacenter", cs.Datacenter))
		return nil, since, err
	}
	if len(pair.Value) == 0 {
		if optional {
			log.Warn(ctx, starterTag, "skip optional config kv is empty",
				log.String("address", cs.Address),
				log.String("kv_path", cs.kvPath),
				log.String("format", cs.format),
				log.String("datacenter", cs.Datacenter))
			return nil, since, nil
		}
		err := errutil.Explain(nil, "consul kv %s is empty", cs.kvPath)
		log.Error(ctx, starterTag, err, "consul kv is empty",
			log.String("address", cs.Address),
			log.String("kv_path", cs.kvPath),
			log.String("format", cs.format),
			log.String("datacenter", cs.Datacenter))
		return nil, since, err
	}

	m, err := reader.Read(cs.format, pair.Value)
	if err != nil {
		log.Error(ctx, starterTag, err, "parse consul kv failed",
			log.String("address", cs.Address),
			log.String("kv_path", cs.kvPath),
			log.String("format", cs.format),
			log.String("datacenter", cs.Datacenter))
		return nil, since, errutil.Explain(err, "parse consul kv %s as %s failed", cs.kvPath, cs.format)
	}

	log.Info(ctx, starterTag, "load consul config success",
		log.String("address", cs.Address),
		log.String("kv_path", cs.kvPath),
		log.String("format", cs.format),
		log.String("datacenter", cs.Datacenter))
	return flatten.Flatten(m), since, nil
}
