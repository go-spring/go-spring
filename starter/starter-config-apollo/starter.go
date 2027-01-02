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

// Package StarterConfigApollo integrates Apollo as a remote configuration
// center for Go-Spring. Blank-importing this package registers an "apollo"
// config provider consumable via spring.config.import, together with the
// bridge that wires remote config changes into the application-wide property
// refresh for live hot-reload.
package StarterConfigApollo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/apolloconfig/agollo/v4"
	agconfig "github.com/apolloconfig/agollo/v4/env/config"
	agextension "github.com/apolloconfig/agollo/v4/extension"
	agstorage "github.com/apolloconfig/agollo/v4/storage"
	agutils "github.com/apolloconfig/agollo/v4/utils"
	"go-spring.org/cloud/actuator/refresh"
	obsconf "go-spring.org/cloud/observability/conf"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/conf/reader"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/netutil"
	"go-spring.org/stdlib/randutil"
)

var starterTag = log.RegisterAppTag("config", "apollo")

func init() {
	// Catalog entry for /components; the full parameter list stays in the
	// hand-written schema.json.
	starter.Component("config-apollo",
		starter.Kind("config"),
		starter.ConfigSchema(&starter.Schema{
			Title:       "spring.config.import (apollo)",
			Type:        "object",
			Description: "Remote config center behind spring.config.import=optional:apollo:<host>:<port>/<namespace>; no bound prefix.",
		}),
	)

	ctrl := newApolloCtrl()
	conf.RegisterProvider("apollo", ctrl)
	gs.Provide(func() refresh.Reporter { return ctrl }).Name("config.apollo.refresh-reporter")
}

// apolloClient is the subset of agollo.Client the controller uses.
type apolloClient interface {
	// GetConfigContent returns the raw namespace content, or "" when the
	// namespace has not been synced yet.
	GetConfigContent(namespace string) string
	// AddChangeListener subscribes the listener to namespace change events,
	// delivered from the client's long-polling goroutines.
	AddChangeListener(listener agstorage.ChangeListener)
	// Close stops the client's long polling, which is what ends the change
	// callbacks at shutdown.
	Close()
}

// agolloClientAdapter adapts a real agollo.Client to apolloClient.
type agolloClientAdapter struct {
	agollo.Client
}

func (a agolloClientAdapter) GetConfigContent(namespace string) string {
	if cfg := a.Client.GetConfig(namespace); cfg != nil {
		return cfg.GetContent()
	}
	return ""
}

// apolloCtrl owns the full lifecycle of apollo configuration: loading
// namespaces, listening for changes, and triggering property refresh.
type apolloCtrl struct {
	mu       sync.Mutex
	clients  map[string]apolloClient
	listened map[string]struct{}
	tracker  *refresh.Tracker

	// ctx is the current watch generation: Close cancels it, so a listener
	// callback from the outgoing generation cannot trigger a refresh after a
	// later Load has installed a new watch. The next generation is minted
	// immediately, so a Load after Close always arms against a live context.
	ctx    context.Context
	cancel context.CancelFunc
}

func newApolloCtrl() *apolloCtrl {
	ctx, cancel := context.WithCancel(log.RootFields())
	return &apolloCtrl{
		clients:  map[string]apolloClient{},
		listened: map[string]struct{}{},
		tracker:  refresh.NewTracker("config"),
		ctx:      ctx,
		cancel:   cancel,
	}
}

// Reports implements refresh.Reporter: the source rows recorded by Load and
// updated by the change listener.
func (c *apolloCtrl) Reports() []refresh.Report { return c.tracker.Reports() }

// Close ends the current watch generation, stops the long polling of every
// client and drops the client and listener caches.
func (c *apolloCtrl) Close() {
	c.mu.Lock()
	c.cancel()
	c.ctx, c.cancel = context.WithCancel(log.RootFields())
	clients := c.clients
	c.clients = map[string]apolloClient{}
	c.listened = map[string]struct{}{}
	c.mu.Unlock()

	for _, cli := range clients {
		cli.Close()
	}
	if n := len(clients); n > 0 {
		log.Info(log.RootFields(), starterTag, "apollo client(s) closed")
	}
}

// configSource holds the parsed components of an apollo provider source.
type configSource struct {
	server    string
	namespace string
	appID     string
	cluster   string
	secret    string
	format    string
}

// parseSource parses a source of the form
// <host>:<port>/<namespace>?appId=..&cluster=..&secret=..&format=..
func parseSource(source string) (configSource, error) {
	u, err := url.Parse("apollo://" + source)
	if err != nil {
		return configSource{}, errutil.Explain(netutil.RedactURLInError(err, "apollo://"+source), "invalid apollo source %q", netutil.RedactURL(source))
	}
	if u.Host == "" {
		return configSource{}, errutil.Explain(nil, "missing apollo server address in %q", netutil.RedactURL(source))
	}
	ns := strings.TrimPrefix(u.Path, "/")
	if ns == "" {
		return configSource{}, errutil.Explain(nil, "missing namespace in %q", netutil.RedactURL(source))
	}
	q := u.Query()
	cs := configSource{
		server:    u.Host,
		namespace: ns,
		appID:     q.Get("appId"),
		cluster:   q.Get("cluster"),
		secret:    q.Get("secret"),
		format:    q.Get("format"),
	}
	if cs.appID == "" {
		return configSource{}, errutil.Explain(nil, "missing appId in %q", netutil.RedactURL(source))
	}
	if cs.cluster == "" {
		cs.cluster = "default"
	}
	if cs.format == "" {
		if ext := strings.TrimPrefix(filepath.Ext(ns), "."); ext != "" {
			cs.format = ext
		} else {
			cs.format = "properties"
		}
	}
	return cs, nil
}

// clientKey builds a cache key for a client: one agollo Client per
// (server, appId, cluster, secret, namespace), so each import's namespace is
// its own synced config.
func clientKey(cs configSource) string {
	return cs.server + "|" + cs.appID + "|" + cs.cluster + "|" + cs.secret + "|" + cs.namespace
}

// clientFor returns a cached agollo Client, creating one if necessary.
func (c *apolloCtrl) clientFor(ctx context.Context, cs configSource) (apolloClient, error) {
	key := clientKey(cs)

	c.mu.Lock()
	defer c.mu.Unlock()

	if cli, ok := c.clients[key]; ok {
		return cli, nil
	}

	// MustStart stays false: the client is created even when the first sync
	// fails, so a listener can always be attached and a namespace created
	// later is picked up. Load classifies an empty namespace with the server
	// instead of trusting this call's outcome.
	cli, err := agollo.StartWithConfig(func() (*agconfig.AppConfig, error) {
		return &agconfig.AppConfig{
			AppID:          cs.appID,
			Cluster:        cs.cluster,
			NamespaceName:  cs.namespace,
			IP:             "http://" + cs.server,
			Secret:         cs.secret,
			IsBackupConfig: false,
			MustStart:      false,
		}, nil
	})
	if err != nil {
		return nil, errutil.Explain(err, "create apollo client for %s failed", cs.server)
	}
	log.Info(ctx, starterTag, "create apollo client success",
		log.String("namespace", cs.namespace),
		log.String("server", cs.server),
		log.String("app_id", cs.appID),
		log.String("cluster", cs.cluster),
	)
	c.clients[key] = agolloClientAdapter{Client: cli}
	return c.clients[key], nil
}

// Load implements conf/provider.Provider. It fetches the namespace content,
// parses it according to the declared format, and installs a change listener
// that triggers an application property refresh.
func (c *apolloCtrl) Load(ctx context.Context, optional bool, source string, _ flatten.Storage) (map[string]string, error) {
	display := netutil.RedactURL(source)
	cs, err := parseSource(source)
	if err != nil {
		c.tracker.Record(display, "", err)
		log.Error(ctx, starterTag, err, "parse apollo source failed", log.String("source", display))
		return nil, err
	}

	cli, err := c.clientFor(ctx, cs)
	if err != nil {
		c.tracker.Record(display, "", err)
		log.Error(ctx, starterTag, err, "create apollo client failed",
			log.String("namespace", cs.namespace),
			log.String("server", cs.server),
			log.String("app_id", cs.appID),
			log.String("cluster", cs.cluster),
		)
		return nil, err
	}

	log.Debug(ctx, starterTag, "loading apollo namespace", func() []log.Field {
		return []log.Field{
			log.String("namespace", cs.namespace),
			log.String("server", cs.server),
			log.String("app_id", cs.appID),
			log.String("cluster", cs.cluster),
		}
	})

	// Install the listener BEFORE the fetch so a later change is never missed.
	c.registerListener(ctx, cli, cs, display)
	m, err := loadFromClient(ctx, cli, cs, optional)
	c.tracker.Record(display, refresh.MapVersion(m), err)
	return m, err
}

// loadFromClient reads the namespace once, applies the optional/empty rules, and
// parses it into flattened properties. The caller installs the listener before
// calling it, so a change landing right after the read is not missed.
func loadFromClient(ctx context.Context, cli apolloClient, cs configSource, optional bool) (map[string]string, error) {
	content := cli.GetConfigContent(cs.namespace)
	if content == "" {
		// An empty cache has two very different causes: the namespace really
		// does not exist or is empty (optional may skip it), or the server
		// could not be read (always a startup error). agollo swallows the sync
		// error, so ask the server directly which one it is.
		res, err := probeNamespace(ctx, cs)
		if err != nil {
			log.Error(ctx, starterTag, err, "probe apollo namespace failed",
				log.String("namespace", cs.namespace),
				log.String("server", cs.server),
				log.String("app_id", cs.appID),
				log.String("cluster", cs.cluster),
			)
			return nil, err
		}
		if res == probeHasContent {
			// The server has content the client did not sync; treating it as
			// empty would start the app without its configuration.
			err := errutil.Explain(nil, "apollo namespace %s did not sync", cs.namespace)
			log.Error(ctx, starterTag, err, "apollo namespace has content but client did not sync it",
				log.String("namespace", cs.namespace),
				log.String("server", cs.server),
				log.String("app_id", cs.appID),
				log.String("cluster", cs.cluster),
			)
			return nil, err
		}
		if optional {
			log.Warn(ctx, starterTag, "skip empty optional apollo namespace",
				log.String("namespace", cs.namespace),
				log.String("server", cs.server),
				log.String("app_id", cs.appID),
				log.String("cluster", cs.cluster),
			)
			return nil, nil
		}
		err = errutil.Explain(nil, "apollo namespace %s is empty", cs.namespace)
		log.Error(ctx, starterTag, err, "apollo namespace is empty",
			log.String("namespace", cs.namespace),
			log.String("server", cs.server),
			log.String("app_id", cs.appID),
			log.String("cluster", cs.cluster),
		)
		return nil, err
	}

	m, err := reader.Read(cs.format, []byte(content))
	if err != nil {
		log.Error(ctx, starterTag, err, "parse apollo namespace failed",
			log.String("namespace", cs.namespace),
			log.String("server", cs.server),
			log.String("app_id", cs.appID),
			log.String("cluster", cs.cluster),
			log.String("format", cs.format),
		)
		return nil, errutil.Explain(err, "parse apollo namespace %s as %s failed", cs.namespace, cs.format)
	}
	log.Info(ctx, starterTag, "load apollo namespace success",
		log.String("namespace", cs.namespace),
		log.String("server", cs.server),
		log.String("app_id", cs.appID),
		log.String("cluster", cs.cluster),
	)
	return flatten.Flatten(m), nil
}

// probeResult classifies what the Apollo config server reports for one
// namespace when the agollo client cache is empty.
type probeResult int

const (
	probeNotFound   probeResult = iota // HTTP 404: the namespace does not exist
	probeEmpty                         // HTTP 200 with no configuration content
	probeHasContent                    // HTTP 200 with configuration content
)

// probeNamespace asks the Apollo config server directly whether cs.namespace
// exists and has content. agollo swallows the sync error (with MustStart false
// StartWithConfig returns a client either way), so this is the only way to
// tell "not found or empty" (optional may skip) from "could not be read" (a
// startup error). It mirrors the configfiles request agollo makes, including
// the access-key signature.
func probeNamespace(ctx context.Context, cs configSource) (probeResult, error) {
	u := fmt.Sprintf("http://%s/configfiles/json/%s/%s/%s?&ip=%s&label=",
		cs.server,
		url.QueryEscape(cs.appID),
		url.QueryEscape(cs.cluster),
		url.QueryEscape(cs.namespace),
		url.QueryEscape(agutils.GetInternal()))

	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u, nil)
	if err != nil {
		return 0, errutil.Explain(err, "probe apollo namespace %s: build request failed", cs.namespace)
	}
	if auth := agextension.GetHTTPAuth(); auth != nil {
		if headers := auth.HTTPHeaders(u, cs.appID, cs.secret); len(headers) > 0 {
			req.Header = headers
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, errutil.Explain(err, "probe apollo namespace %s at %s failed", cs.namespace, cs.server)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, errutil.Explain(err, "probe apollo namespace %s: read response failed", cs.namespace)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		if emptyConfigBody(body) {
			return probeEmpty, nil
		}
		return probeHasContent, nil
	case http.StatusNotFound:
		return probeNotFound, nil
	default:
		return 0, errutil.Explain(nil, "probe apollo namespace %s at %s failed: status %d", cs.namespace, cs.server, resp.StatusCode)
	}
}

// emptyConfigBody reports whether a configfiles/json response carries no
// configuration, e.g. an empty body, {} or {"content": ""}.
func emptyConfigBody(body []byte) bool {
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return true
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return false
	}
	for _, v := range m {
		if s, ok := v.(string); ok && s == "" {
			continue
		}
		return false
	}
	return true
}

// registerListener installs an agollo change listener for the client,
// deduplicated across repeated Load calls.
func (c *apolloCtrl) registerListener(ctx context.Context, cli apolloClient, cs configSource, display string) {
	lk := clientKey(cs)

	c.mu.Lock()
	if _, ok := c.listened[lk]; ok {
		c.mu.Unlock()
		return
	}
	c.listened[lk] = struct{}{}
	genCtx := c.ctx
	c.mu.Unlock()

	log.Info(ctx, starterTag, "watching apollo namespace for changes",
		log.String("namespace", cs.namespace),
		log.String("server", cs.server),
		log.String("app_id", cs.appID),
		log.String("cluster", cs.cluster),
	)
	cli.AddChangeListener(&apolloListener{ctx: genCtx, tracker: c.tracker, source: display})
}

// apolloListener adapts agollo's ChangeListener to the refresh trigger.
type apolloListener struct {
	ctx     context.Context
	tracker *refresh.Tracker
	source  string
}

func (l *apolloListener) OnChange(ev *agstorage.ChangeEvent) {
	if l.ctx.Err() != nil {
		return
	}
	// agollo hands the listener no change revision, so the namespace is the
	// whole native identity available.
	ctx := log.RootFields(
		log.String("trace_id", randutil.Hex(16)),
		log.String("namespace", ev.Namespace))
	log.Info(ctx, starterTag, "apollo namespace changed, triggering refresh")
	err := obsconf.Refresh(ctx, gs.RefreshProperties)
	l.tracker.Triggered(l.source, err)
}

// OnNewestChange must exist to satisfy agstorage.ChangeListener but is a
// deliberate no-op: agollo dispatches it unconditionally alongside OnChange
// on every config fetch, so refreshing here would double-fire (and race) a
// full property refresh on each real change.
func (l *apolloListener) OnNewestChange(ev *agstorage.FullChangeEvent) {}
