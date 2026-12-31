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

// Package StarterConfigNacos integrates Nacos as a remote configuration
// center for Go-Spring. Blank-importing this package registers a "nacos"
// config provider that can be consumed via spring.config.import, together with
// the bridge that wires remote config changes into the application-wide
// property refresh for live hot-reload.
package StarterConfigNacos

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/cloud/actuator/refresh"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/conf/reader"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	StarterNacos "go-spring.org/starter-nacos"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/netutil"
)

var starterTag = log.RegisterAppTag("config", "nacos")

func init() {
	// Catalog entry for /components; the full parameter list stays in the
	// hand-written schema.json.
	starter.Component("config-nacos",
		starter.Kind("config"),
		starter.ConfigSchema(&starter.Schema{
			Title:       "spring.config.import (nacos)",
			Type:        "object",
			Description: "Remote config center behind spring.config.import=optional:nacos:<host>:<port>/<data-id>; no bound prefix.",
		}),
	)

	ctrl := newNacosCtrl()
	conf.RegisterProvider("nacos", ctrl)
	gs.Provide(func() refresh.Reporter { return ctrl }).Name("configNacosRefreshReporter")
}

// nacosClient is the slice of the Nacos config client this starter consumes,
// satisfied by the shared [StarterNacos.ConfigClient] (and by the test fake),
// so the dependency surface is explicit.
type nacosClient interface {
	GetConfig(ctx context.Context, param vo.ConfigParam) (string, error)
	ListenConfig(ctx context.Context, param vo.ConfigParam) error
	Close() error
}

// nacosCtrl owns the full lifecycle of nacos configuration: loading configs
// through its client cache, and listening for changes through the embedded
// watchCore. Its clients are bootstrap infrastructure: they exist
// before the container does and therefore deliberately opt out of
// observability and governance wiring — don't "fix" that here; consumers
// that need instrumented clients (e.g. the governance source) build their
// own.
type nacosCtrl struct {
	watch    watchCore
	clientMu sync.Mutex
	clients  map[string]nacosClient
}

func newNacosCtrl() *nacosCtrl {
	return &nacosCtrl{
		clients: map[string]nacosClient{},
		watch:   newWatchCore(),
	}
}

// Reports implements refresh.Reporter: the source rows recorded by Load and
// updated by the change listener.
func (c *nacosCtrl) Reports() []refresh.Report { return c.watch.tracker.Reports() }

// Close closes every client — which stops its listeners and polling.
func (c *nacosCtrl) Close() {
	c.watch.Close()
	c.clientMu.Lock()
	clients := c.clients
	c.clients = map[string]nacosClient{}
	c.clientMu.Unlock()

	for _, cli := range clients {
		_ = cli.Close()
	}
}

// settingsPrefix is the fixed property block for the nacos config provider's
// connection settings (the shared [StarterNacos.Settings], bound flat).
const settingsPrefix = "spring.config.nacos"

// configSource holds the parsed components of a nacos provider source string.
// The connection settings live in the shared [StarterNacos.Settings] block;
// legacy sources map their URL fields onto it, while a source loaded with a
// [settingsPrefix] block in configuration binds the whole block (every field,
// including TLS) and takes only the data id from the URL.
type configSource struct {
	StarterNacos.Settings
	dataID  string
	group   string
	retryMs int
	format  string
	// display is the redacted source string identifying the row in the
	// refresh report; set by Load.
	display string
}

// parseSource parses a provider source. The legacy form is
// <host>:<port>[,<host>:<port>...]/<dataId>?group=..&namespace=..&format=..&username=..&password=..&timeoutMs=..&retryMs=..
//
// The host part is split by hand BEFORE url.Parse: a comma-separated address
// list in the authority would otherwise fail the port validation (the commas
// end up in the port), and the list is the same shorthand the `server` property
// key accepts.
//
// When storage carries the [settingsPrefix] block, the part before `?` is the
// data id alone and the connection Settings are bound from that block;
// explicit query values still override their settings field.
func parseSource(source string, storage flatten.Storage) (configSource, error) {
	var cs configSource

	pathPart, query, _ := strings.Cut(source, "?")
	q, err := url.ParseQuery(query)
	if err != nil {
		return configSource{}, errutil.Explain(netutil.RedactURLInError(err, source), "invalid nacos source %q", netutil.RedactURL(source))
	}

	if storage != nil && storage.Exists(settingsPrefix) {
		if err := conf.Bind(storage, &cs.Settings, "${"+settingsPrefix+"}"); err != nil {
			return configSource{}, errutil.Explain(err, "bind nacos settings %q failed", settingsPrefix)
		}
		dataID, err := url.PathUnescape(strings.TrimPrefix(pathPart, "/"))
		if err != nil {
			return configSource{}, errutil.Explain(err, "invalid nacos source %q", netutil.RedactURL(source))
		}
		cs.dataID = dataID
		if q.Has("namespace") {
			cs.Namespace = q.Get("namespace")
		}
		if q.Has("username") {
			cs.Username = q.Get("username")
		}
		if q.Has("password") {
			cs.Password = q.Get("password")
		}
	} else {
		serverPart, rest, hasDataID := strings.Cut(source, "/")
		if serverPart == "" {
			return configSource{}, errutil.Explain(nil, "missing nacos server address in %q", netutil.RedactURL(source))
		}
		if !hasDataID {
			return configSource{}, errutil.Explain(nil, "missing data id in %q", netutil.RedactURL(source))
		}
		u, err := url.Parse("nacos://x/" + rest) // only the dataId + query are parsed
		if err != nil {
			return configSource{}, errutil.Explain(netutil.RedactURLInError(err, "nacos://x/"+rest), "invalid nacos source %q", netutil.RedactURL(source))
		}
		dataID := strings.TrimPrefix(u.Path, "/")
		if dataID == "" {
			return configSource{}, errutil.Explain(nil, "missing data id in %q", netutil.RedactURL(source))
		}
		q = u.Query()
		cs.dataID = dataID
		cs.Namespace = q.Get("namespace")
		cs.Username = q.Get("username")
		cs.Password = q.Get("password")
		cs.Timeout = 5 * time.Second
		for a := range strings.SplitSeq(serverPart, ",") {
			if a = strings.TrimSpace(a); a != "" {
				cs.Servers = append(cs.Servers, a)
			}
		}
		if len(cs.Servers) == 0 {
			return configSource{}, errutil.Explain(nil, "missing nacos server address in %q", netutil.RedactURL(source))
		}
	}
	if cs.dataID == "" {
		return configSource{}, errutil.Explain(nil, "missing data id in %q", netutil.RedactURL(source))
	}
	if len(cs.Servers) == 0 {
		return configSource{}, errutil.Explain(nil, "missing nacos server address in %q", netutil.RedactURL(source))
	}
	cs.group = q.Get("group")
	if cs.group == "" {
		cs.group = "DEFAULT_GROUP"
	}
	cs.format = q.Get("format")
	if cs.format == "" {
		if ext := strings.TrimPrefix(filepath.Ext(cs.dataID), "."); ext != "" {
			cs.format = ext
		} else {
			cs.format = "properties"
		}
	}
	if v := q.Get("timeoutMs"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil || n == 0 {
			return configSource{}, errutil.Explain(err, "invalid timeoutMs in %q", netutil.RedactURL(source))
		}
		cs.Timeout = time.Duration(n) * time.Millisecond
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

// clientFor returns a cached client for the source, creating one if necessary.
func (c *nacosCtrl) clientFor(ctx context.Context, cs configSource) (nacosClient, error) {
	key := clientKey(cs)

	c.clientMu.Lock()
	defer c.clientMu.Unlock()

	if cli, ok := c.clients[key]; ok {
		return cli, nil
	}

	cli, err := StarterNacos.NewConfigClient(cs.Settings)
	if err != nil {
		return nil, errutil.Explain(err, "create nacos config client for %s failed", strings.Join(cs.Servers, ","))
	}
	log.Info(ctx, starterTag, "create nacos client success",
		log.String("servers", strings.Join(cs.Servers, ",")),
		log.String("data_id", cs.dataID),
		log.String("format", cs.format),
		log.String("group", cs.group))
	c.clients[key] = cli
	return cli, nil
}

// Load implements conf/provider.Provider. It fetches configuration content
// from Nacos, parses it according to the declared format, and installs a
// change listener that triggers an application property refresh.
func (c *nacosCtrl) Load(ctx context.Context, optional bool, source string, storage flatten.Storage) (map[string]string, error) {
	display := netutil.RedactURL(source)
	cs, err := parseSource(source, storage)
	if err != nil {
		c.watch.tracker.Record(display, "", err)
		log.Error(ctx, starterTag, err, "parse nacos source failed",
			log.String("source", display))
		return nil, err
	}
	cs.display = display

	log.Debug(ctx, starterTag, "loading nacos config", func() []log.Field {
		return []log.Field{
			log.String("servers", strings.Join(cs.Servers, ",")),
			log.String("data_id", cs.dataID),
			log.String("format", cs.format),
			log.String("group", cs.group),
		}
	})

	cli, err := c.clientFor(ctx, cs)
	if err != nil {
		c.watch.tracker.Record(display, "", err)
		log.Error(ctx, starterTag, err, "create nacos client failed",
			log.String("servers", strings.Join(cs.Servers, ",")),
			log.String("data_id", cs.dataID),
			log.String("format", cs.format),
			log.String("group", cs.group))
		return nil, err
	}

	c.watch.registerWatch(cli, cs)
	m, err := loadFromClient(ctx, cli, cs, optional)
	c.watch.tracker.Record(display, refresh.MapVersion(m), err)
	return m, err
}

// loadFromClient reads the data id once, applies the optional/empty rules, and
// parses it into flattened properties. The caller installs the listener before
// calling it, so a change landing right after the read is not missed.
func loadFromClient(ctx context.Context, cli nacosClient, cs configSource, optional bool) (map[string]string, error) {
	content, err := cli.GetConfig(ctx, vo.ConfigParam{DataId: cs.dataID, Group: cs.group})
	if err != nil {
		if optional {
			log.Warn(ctx, starterTag, "skip optional config get failed",
				log.String("servers", strings.Join(cs.Servers, ",")),
				log.String("data_id", cs.dataID),
				log.String("format", cs.format),
				log.String("group", cs.group),
				log.Err(err))
			return nil, nil
		}
		log.Error(ctx, starterTag, err, "get nacos config failed",
			log.String("servers", strings.Join(cs.Servers, ",")),
			log.String("data_id", cs.dataID),
			log.String("format", cs.format),
			log.String("group", cs.group))
		return nil, errutil.Explain(err, "get nacos config %s/%s failed", cs.group, cs.dataID)
	}
	if content == "" {
		if optional {
			log.Warn(ctx, starterTag, "skip optional config is empty",
				log.String("servers", strings.Join(cs.Servers, ",")),
				log.String("data_id", cs.dataID),
				log.String("format", cs.format),
				log.String("group", cs.group))
			return nil, nil
		}
		err := errutil.Explain(nil, "nacos config %s/%s is empty", cs.group, cs.dataID)
		log.Error(ctx, starterTag, err, "nacos config is empty",
			log.String("servers", strings.Join(cs.Servers, ",")),
			log.String("data_id", cs.dataID),
			log.String("format", cs.format),
			log.String("group", cs.group))
		return nil, err
	}

	m, err := reader.Read(cs.format, []byte(content))
	if err != nil {
		log.Error(ctx, starterTag, err, "parse nacos config failed",
			log.String("servers", strings.Join(cs.Servers, ",")),
			log.String("data_id", cs.dataID),
			log.String("format", cs.format),
			log.String("group", cs.group))
		return nil, errutil.Explain(err, "parse nacos config %s/%s as %s failed", cs.group, cs.dataID, cs.format)
	}

	log.Info(ctx, starterTag, "load nacos config success",
		log.String("servers", strings.Join(cs.Servers, ",")),
		log.String("data_id", cs.dataID),
		log.String("format", cs.format),
		log.String("group", cs.group))
	return flatten.Flatten(m), nil
}
