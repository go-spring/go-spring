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

// Package StarterConfigEtcd integrates etcd as a remote configuration
// center for Go-Spring. Blank-importing this package registers an "etcd"
// config provider that can be consumed via spring.config.import, together with
// the bridge that wires remote config changes into the application-wide
// property refresh for live hot-reload.
package StarterConfigEtcd

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"go-spring.org/cloud/actuator/refresh"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/conf/reader"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	StarterEtcd "go-spring.org/starter-etcd"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/netutil"
	clientv3 "go.etcd.io/etcd/client/v3"
)

var starterTag = log.RegisterAppTag("config", "etcd")

func init() {
	// Catalog entry for /components; the full parameter list stays in the
	// hand-written schema.json.
	starter.Component("config-etcd",
		starter.Kind("config"),
		starter.ConfigSchema(&starter.Schema{
			Title:       "spring.config.import (etcd)",
			Type:        "object",
			Description: "Remote config center behind spring.config.import=optional:etcd:<host>:<port>/<key>; no bound prefix.",
		}),
	)

	ctrl := newEtcdCtrl()
	conf.RegisterProvider("etcd", ctrl)
	gs.Provide(func() refresh.Reporter { return ctrl }).Name("configEtcdRefreshReporter")
}

// etcdClient is the slice of the etcd client this starter consumes. It exists so
// tests can fake the etcd backend without a live server, mirroring consul's
// kvAPI.
type etcdClient interface {
	Get(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.GetResponse, error)
	Watch(ctx context.Context, key string, opts ...clientv3.OpOption) clientv3.WatchChan
	Close() error
}

// etcdCtrl owns the full lifecycle of etcd configuration: loading keys
// through its client cache, and watching for changes through the embedded
// watchCore. Its clients are bootstrap infrastructure: they exist
// before the container does and therefore deliberately opt out of
// observability and governance wiring — don't "fix" that here; consumers
// that need instrumented clients (e.g. the governance source) build their
// own.
type etcdCtrl struct {
	watch    watchCore
	clientMu sync.Mutex
	clients  map[string]etcdClient
}

func newEtcdCtrl() *etcdCtrl {
	return &etcdCtrl{
		clients: map[string]etcdClient{},
		watch:   newWatchCore(),
	}
}

// Reports implements refresh.Reporter: the source rows recorded by Load and
// updated by the change watcher.
func (c *etcdCtrl) Reports() []refresh.Report { return c.watch.tracker.Reports() }

// Close stops every watch goroutine and closes every client.
func (c *etcdCtrl) Close() {
	c.watch.Close()

	c.clientMu.Lock()
	clients := c.clients
	c.clients = map[string]etcdClient{}
	c.clientMu.Unlock()

	for _, cli := range clients {
		if err := cli.Close(); err != nil {
			log.Warn(log.RootFields(), starterTag, "closing etcd client failed",
				log.Err(err))
		}
	}

	if len(clients) > 0 {
		log.Info(log.RootFields(), starterTag, "etcd clients closed")
	}
}

// settingsPrefix is the fixed property block for the etcd config provider's
// connection settings (the shared [StarterEtcd.Settings], bound flat).
const settingsPrefix = "spring.config.etcd"

// configSource holds the parsed components of an etcd provider source string.
// The connection settings live in the shared [StarterEtcd.Settings] block;
// legacy sources map their URL fields onto it, while a source loaded with a
// [settingsPrefix] block in configuration binds the whole block (every field,
// including TLS) and takes only the key from the URL.
type configSource struct {
	StarterEtcd.Settings
	key     string
	format  string
	retryMs int
	// display is the redacted source string identifying the row in the
	// refresh report; set by Load.
	display string
}

// parseSource parses a provider source. The legacy form is
// <host>:<port>/<key>?format=..&username=..&password=..&dialTimeout=..&retryMs=..
//
// When storage carries the [settingsPrefix] block, the part before `?` is the
// key alone and the connection Settings are bound from that block; explicit
// query values still override their settings field.
func parseSource(source string, storage flatten.Storage) (configSource, error) {
	pathPart, query, _ := strings.Cut(source, "?")
	q, err := url.ParseQuery(query)
	if err != nil {
		return configSource{}, errutil.Explain(netutil.RedactURLInError(err, source), "invalid etcd source %q", netutil.RedactURL(source))
	}

	var cs configSource
	if storage != nil && storage.Exists(settingsPrefix) {
		if err := conf.Bind(storage, &cs.Settings, "${"+settingsPrefix+"}"); err != nil {
			return configSource{}, errutil.Explain(err, "bind etcd settings %q failed", settingsPrefix)
		}
		key, err := url.PathUnescape(strings.TrimPrefix(pathPart, "/"))
		if err != nil {
			return configSource{}, errutil.Explain(err, "invalid etcd source %q", netutil.RedactURL(source))
		}
		if key == "" {
			return configSource{}, errutil.Explain(nil, "missing etcd key in %q", netutil.RedactURL(source))
		}
		cs.key = key
		if q.Has("username") {
			cs.Username = q.Get("username")
		}
		if q.Has("password") {
			cs.Password = q.Get("password")
		}
	} else {
		u, err := url.Parse("etcd://" + source)
		if err != nil {
			return configSource{}, errutil.Explain(netutil.RedactURLInError(err, "etcd://"+source), "invalid etcd source %q", netutil.RedactURL(source))
		}
		if u.Host == "" {
			return configSource{}, errutil.Explain(nil, "missing etcd server address in %q", netutil.RedactURL(source))
		}
		key := strings.TrimPrefix(u.Path, "/")
		if key == "" {
			return configSource{}, errutil.Explain(nil, "missing etcd key in %q", netutil.RedactURL(source))
		}
		q = u.Query()
		cs.Endpoints = []string{u.Host}
		cs.key = key
		cs.Username = q.Get("username")
		cs.Password = q.Get("password")
		cs.DialTimeout = 5 * time.Second
	}
	if len(cs.Endpoints) == 0 {
		return configSource{}, errutil.Explain(nil, "missing etcd server address in %q", netutil.RedactURL(source))
	}
	cs.format = q.Get("format")
	if cs.format == "" {
		if ext := strings.TrimPrefix(filepath.Ext(cs.key), "."); ext != "" {
			cs.format = ext
		} else {
			cs.format = "properties"
		}
	}
	if v := q.Get("dialTimeout"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return configSource{}, errutil.Explain(err, "invalid dialTimeout in %q", netutil.RedactURL(source))
		}
		cs.DialTimeout = d
	}
	cs.retryMs = 5000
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

// clientFor returns a cached client for the source, creating one if necessary.
func (c *etcdCtrl) clientFor(ctx context.Context, cs configSource) (etcdClient, error) {
	key := clientKey(cs)

	c.clientMu.Lock()
	defer c.clientMu.Unlock()

	if cli, ok := c.clients[key]; ok {
		return cli, nil
	}

	cli, err := StarterEtcd.New(cs.Settings)
	if err != nil {
		return nil, errutil.Explain(err, "create etcd client for %s failed", strings.Join(cs.Endpoints, ","))
	}
	log.Info(ctx, starterTag, "create etcd client success",
		log.String("endpoint", strings.Join(cs.Endpoints, ",")),
		log.String("format", cs.format),
		log.String("key", cs.key))
	c.clients[key] = cli
	return cli, nil
}

// Load implements conf/provider.Provider. It fetches configuration content
// from etcd, parses it according to the declared format, and installs a
// change watcher that triggers an application property refresh.
func (c *etcdCtrl) Load(ctx context.Context, optional bool, source string, storage flatten.Storage) (map[string]string, error) {
	display := netutil.RedactURL(source)
	cs, err := parseSource(source, storage)
	if err != nil {
		c.watch.tracker.Record(display, "", err)
		log.Error(ctx, starterTag, err, "parse etcd source failed",
			log.String("source", display))
		return nil, err
	}
	cs.display = display

	log.Debug(ctx, starterTag, "loading etcd config", func() []log.Field {
		return []log.Field{
			log.String("endpoint", strings.Join(cs.Endpoints, ",")),
			log.String("format", cs.format),
			log.String("key", cs.key),
		}
	})

	cli, err := c.clientFor(ctx, cs)
	if err != nil {
		c.watch.tracker.Record(display, "", err)
		log.Error(ctx, starterTag, err, "create etcd client failed",
			log.String("endpoint", strings.Join(cs.Endpoints, ",")),
			log.String("format", cs.format),
			log.String("key", cs.key))
		return nil, err
	}

	// Read first to learn the key's revision, then install the watcher seeded
	// with it; the watch then replays any change since that read instead of
	// skipping it. Registering regardless of the read's outcome keeps the
	// "missing optional key is still watched" behaviour.
	m, since, err := loadFromClient(ctx, cli, cs, optional)
	c.watch.tracker.Record(display, refresh.MapVersion(m), err)
	c.watch.registerWatch(cli, cs, optional, since)
	if err != nil {
		return nil, err
	}
	return m, nil
}

// loadFromClient reads the key once, applies the optional/empty rules, and
// parses it into flattened properties. It also returns the store revision the
// read observed (0 when unknown), which the caller seeds the watcher with so
// the watch resumes from exactly there.
func loadFromClient(ctx context.Context, cli etcdClient, cs configSource, optional bool) (map[string]string, int64, error) {
	getCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, err := cli.Get(getCtx, cs.key)
	var since int64
	if resp != nil {
		since = resp.Header.Revision
	}
	if err != nil {
		if optional {
			log.Warn(ctx, starterTag, "skip optional config get key failed",
				log.String("endpoint", strings.Join(cs.Endpoints, ",")),
				log.String("format", cs.format),
				log.String("key", cs.key),
				log.Err(err))
			return nil, since, nil
		}
		log.Error(ctx, starterTag, err, "get etcd key failed",
			log.String("endpoint", strings.Join(cs.Endpoints, ",")),
			log.String("format", cs.format),
			log.String("key", cs.key))
		return nil, since, errutil.Explain(err, "get etcd key %s failed", cs.key)
	}
	if len(resp.Kvs) == 0 {
		if optional {
			log.Warn(ctx, starterTag, "skip optional config key is empty",
				log.String("endpoint", strings.Join(cs.Endpoints, ",")),
				log.String("format", cs.format),
				log.String("key", cs.key))
			return nil, since, nil
		}
		err := errutil.Explain(nil, "etcd key %s is empty", cs.key)
		log.Error(ctx, starterTag, err, "etcd key is empty",
			log.String("endpoint", strings.Join(cs.Endpoints, ",")),
			log.String("format", cs.format),
			log.String("key", cs.key))
		return nil, since, err
	}

	content := resp.Kvs[0].Value
	m, err := reader.Read(cs.format, content)
	if err != nil {
		log.Error(ctx, starterTag, err, "parse etcd key failed",
			log.String("endpoint", strings.Join(cs.Endpoints, ",")),
			log.String("format", cs.format),
			log.String("key", cs.key))
		return nil, since, errutil.Explain(err, "parse etcd key %s as %s failed", cs.key, cs.format)
	}

	log.Info(ctx, starterTag, "load etcd config success",
		log.String("endpoint", strings.Join(cs.Endpoints, ",")),
		log.String("format", cs.format),
		log.String("key", cs.key))
	return flatten.Flatten(m), since, nil
}
