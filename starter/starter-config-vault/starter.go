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

// Package StarterConfigVault integrates HashiCorp Vault as a remote
// configuration center for Go-Spring. Blank-importing this package registers a
// "vault" config provider that can be consumed via spring.config.import, together
// with the bridge that wires secret changes into the application-wide property
// refresh for live hot-reload.
package StarterConfigVault

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/vault/api"
	"go-spring.org/cloud/actuator/refresh"
	"go-spring.org/cloud/security"
	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/conf/reader"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/netutil"
)

var starterTag = log.RegisterAppTag("config", "vault")

func init() {
	// Catalog entry for /components; the full parameter list stays in the
	// hand-written schema.json.
	starter.Component("config-vault",
		starter.Kind("config"),
		starter.ConfigSchema(&starter.Schema{
			Title:       "spring.config.import (vault)",
			Type:        "object",
			Description: "Remote config center behind spring.config.import=optional:vault:<host>:<port>/<mount>/<path>; the spring.config.vault block carries tls.*.",
		}),
	)

	ctrl := newVaultCtrl()
	conf.RegisterProvider("vault", ctrl)
	gs.Provide(func() refresh.Reporter { return ctrl }).Name("configVaultRefreshReporter")
}

// vaultKV is one KV read on a mount, and vaultClient is the slice of the Vault
// client this starter consumes. They exist so tests can fake the Vault backend
// without a live server, mirroring consul's kvAPI.
//
// The adapter is needed because *api.Client's KVv1/KVv2 return concrete types
// and Go has no covariant returns, so it cannot satisfy these interfaces as
// written.
type vaultKV interface {
	Get(ctx context.Context, path string) (*api.KVSecret, error)
}

type vaultClient interface {
	KVv1(mount string) vaultKV
	KVv2(mount string) vaultKV
}

type realVault struct{ c *api.Client }

func (r realVault) KVv1(mount string) vaultKV { return r.c.KVv1(mount) }
func (r realVault) KVv2(mount string) vaultKV { return r.c.KVv2(mount) }

// vaultCtrl owns the full lifecycle of vault configuration: loading secrets
// through its client cache, and polling for changes through its watchCore,
// which also keeps the loaded-fingerprint baseline. The two sides keep
// separate mutexes: the client cache never contends with the pollers.
type vaultCtrl struct {
	watch    watchCore
	clientMu sync.Mutex
	clients  map[string]vaultClient
}

func newVaultCtrl() *vaultCtrl {
	return &vaultCtrl{
		clients: map[string]vaultClient{},
		watch:   newWatchCore(),
	}
}

// Reports implements refresh.Reporter: the source rows recorded by Load and
// updated by the change poller.
func (c *vaultCtrl) Reports() []refresh.Report { return c.watch.tracker.Reports() }

// Close stops every poll goroutine. It implements provider.Provider.
func (c *vaultCtrl) Close() {
	c.watch.Close()
	c.clientMu.Lock()
	c.clients = map[string]vaultClient{}
	c.clientMu.Unlock()
}

// settingsPrefix is the fixed property block for the vault config provider's
// transport settings, bound only when the key is present in configuration.
const settingsPrefix = "spring.config.vault"

// Settings is the spring.config.vault block. It carries the shared tls block
// and nothing else: the server address, scheme and token stay in the import
// string, so a source keeps its shape whether or not the block is present.
// TLS.Enabled implies the https scheme unless the source already names a
// non-http scheme, so a private Vault is reached with the block alone.
type Settings struct {
	// TLS configures the certificate surface of the Vault connection: a CA
	// bundle (tls.ca-file) for a Vault with a private certificate, a client
	// key pair (tls.cert-file / tls.key-file) when Vault requires one, the
	// expected peer name (tls.server-name) and an insecure escape hatch. Off
	// by default — the connection is then plain http and untouched by the SDK.
	TLS security.TLSConfig `value:"${tls}"`
}

// configSource holds the parsed components of a vault provider source string.
// The transport settings live in the [Settings] block, bound from
// [settingsPrefix] when configuration carries it.
type configSource struct {
	Settings
	address   string
	namespace string
	token     string
	mount     string
	path      string
	kvVersion int
	key       string
	format    string
	prefix    string
	pollMs    int
	timeoutMs int
	// display is the redacted source string identifying the row in the
	// refresh report; set by Load.
	display string
}

// parseSource parses a provider source of the form
// <host>:<port>/<mount>/<path>?kvVersion=..&token=..&namespace=..&scheme=..&key=..&format=..&prefix=..&pollMs=..&timeoutMs=..
//
// When storage carries the [settingsPrefix] block, the [Settings] bind from
// it; the query keeps every other knob.
func parseSource(source string, storage flatten.Storage) (configSource, error) {
	u, err := url.Parse("vault://" + source)
	if err != nil {
		return configSource{}, errutil.Explain(netutil.RedactURLInError(err, "vault://"+source), "invalid vault source %q", netutil.RedactURL(source))
	}
	if u.Host == "" {
		return configSource{}, errutil.Explain(nil, "missing vault server address in %q", netutil.RedactURL(source))
	}
	full := strings.TrimPrefix(u.Path, "/")
	mount, path, ok := strings.Cut(full, "/")
	if !ok || mount == "" || path == "" {
		return configSource{}, errutil.Explain(nil, "vault path must be <mount>/<path>, got %q", full)
	}

	var cs configSource
	if storage != nil && storage.Exists(settingsPrefix) {
		if err := conf.Bind(storage, &cs.Settings, "${"+settingsPrefix+"}"); err != nil {
			return configSource{}, errutil.Explain(err, "bind vault settings %q failed", settingsPrefix)
		}
	}

	q := u.Query()
	scheme := q.Get("scheme")
	if scheme == "" {
		scheme = "http"
	}
	if cs.TLS.Enabled && scheme == "http" {
		scheme = "https"
	}
	cs.address = scheme + "://" + u.Host
	cs.namespace = q.Get("namespace")
	cs.mount = mount
	cs.path = path
	cs.key = q.Get("key")
	cs.format = q.Get("format")
	cs.prefix = q.Get("prefix")
	cs.kvVersion = 2
	cs.pollMs = 5000
	cs.timeoutMs = 5000
	if cs.format == "" {
		cs.format = "properties"
	}
	if v := q.Get("kvVersion"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || (n != 1 && n != 2) {
			return configSource{}, errutil.Explain(nil, "kvVersion must be 1 or 2, got %q", v)
		}
		cs.kvVersion = n
	}
	if v := q.Get("pollMs"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return configSource{}, errutil.Explain(nil, "invalid pollMs in %q", netutil.RedactURL(source))
		}
		cs.pollMs = n
	}
	if v := q.Get("timeoutMs"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return configSource{}, errutil.Explain(nil, "invalid timeoutMs in %q", netutil.RedactURL(source))
		}
		cs.timeoutMs = n
	}

	token, err := resolveToken(q)
	if err != nil {
		return configSource{}, err
	}
	cs.token = token
	return cs, nil
}

// resolveToken locates the Vault token, preferring out-of-band sources.
func resolveToken(q url.Values) (string, error) {
	if v := q.Get("token"); v != "" {
		return v, nil
	}
	if v := os.Getenv("VAULT_TOKEN"); v != "" {
		return v, nil
	}
	path := q.Get("tokenFile")
	if path == "" {
		path = os.Getenv("VAULT_TOKEN_FILE")
	}
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return "", errutil.Explain(err, "read vault token file %q failed", path)
		}
		if t := strings.TrimSpace(string(b)); t != "" {
			return t, nil
		}
	}
	return "", errutil.Explain(nil, "no vault token found (set VAULT_TOKEN, VAULT_TOKEN_FILE, or the token query parameter)")
}

// clientKey builds a cache key for a client. The tls block is part of it:
// two sources on the same address with different certificates need two clients.
func clientKey(cs configSource) string {
	return cs.address + "|" + cs.namespace + "|" + cs.token + "|" + fmt.Sprintf("%+v", cs.TLS)
}

// vaultTLS maps the shared tls block into the SDK's api.TLSConfig: the one
// place our key names meet the SDK's. It answers nil while the block is off,
// so an untouched config never reaches ConfigureTLS. The file paths are
// handed over as they are — the SDK loads them, so a bad path fails at client
// creation instead of at the first read.
func vaultTLS(t security.TLSConfig) *api.TLSConfig {
	if !t.Enabled {
		return nil
	}
	return &api.TLSConfig{
		CACert:        t.CAFile,
		ClientCert:    t.CertFile,
		ClientKey:     t.KeyFile,
		TLSServerName: t.ServerName,
		Insecure:      t.InsecureSkipVerify,
	}
}

// clientFor returns a cached client for the source, creating one if necessary.
// Its log line takes the source fields from ctx, which Load has already stamped.
func (c *vaultCtrl) clientFor(ctx context.Context, cs configSource) (vaultClient, error) {
	key := clientKey(cs)

	c.clientMu.Lock()
	defer c.clientMu.Unlock()

	if cli, ok := c.clients[key]; ok {
		return cli, nil
	}

	cfg := api.DefaultConfig()
	cfg.Address = cs.address
	if tlsCfg := vaultTLS(cs.TLS); tlsCfg != nil {
		if err := cfg.ConfigureTLS(tlsCfg); err != nil {
			return nil, errutil.Explain(err, "vault: configure tls for %s failed", cs.address)
		}
	}
	cli, err := api.NewClient(cfg)
	if err != nil {
		return nil, errutil.Explain(err, "create vault client for %s failed", cs.address)
	}
	cli.SetToken(cs.token)
	if cs.namespace != "" {
		cli.SetNamespace(cs.namespace)
	}
	log.Info(ctx, starterTag, "create vault client success",
		log.String("address", cs.address),
		log.String("mount", cs.mount),
		log.String("format", cs.format),
		log.Int("kv_version", cs.kvVersion),
		log.String("key", cs.key),
		log.String("path", cs.path))
	v := realVault{cli}
	c.clients[key] = v
	return v, nil
}

// Load implements conf/provider.Provider. It reads a KV secret, turns it into
// a flattened property map, and installs a polling watcher that triggers an
// application property refresh when the secret changes.
func (c *vaultCtrl) Load(ctx context.Context, optional bool, source string, storage flatten.Storage) (map[string]string, error) {
	display := netutil.RedactURL(source)
	cs, err := parseSource(source, storage)
	if err != nil {
		c.watch.tracker.Record(display, "", err)
		log.Error(ctx, starterTag, err, "parse vault source failed",
			log.String("source", display))
		return nil, err
	}
	cs.display = display

	log.Debug(ctx, starterTag, "loading vault config", func() []log.Field {
		return []log.Field{
			log.String("address", cs.address),
			log.String("mount", cs.mount),
			log.String("format", cs.format),
			log.Int("kv_version", cs.kvVersion),
			log.String("key", cs.key),
			log.String("path", cs.path),
		}
	})

	cli, err := c.clientFor(ctx, cs)
	if err != nil {
		c.watch.tracker.Record(display, "", err)
		log.Error(ctx, starterTag, err, "create vault client failed",
			log.String("address", cs.address),
			log.String("mount", cs.mount),
			log.String("format", cs.format),
			log.Int("kv_version", cs.kvVersion),
			log.String("key", cs.key),
			log.String("path", cs.path))
		return nil, err
	}

	c.watch.registerWatch(cli, cs, c.readSecret)
	m, err := c.loadFromClient(ctx, cli, cs, optional)
	c.watch.tracker.Record(display, refresh.MapVersion(m), err)
	return m, err
}

// loadFromClient reads the secret once, applies the optional/not-found rules,
// and parses it into flattened properties. The caller installs the watcher
// before calling it, so a change landing right after the read is not missed.
func (c *vaultCtrl) loadFromClient(ctx context.Context, cli vaultClient, cs configSource, optional bool) (map[string]string, error) {
	data, err := c.readSecret(ctx, cli, cs)
	if err != nil {
		if optional {
			log.Warn(ctx, starterTag, "skip optional config read secret failed",
				log.String("address", cs.address),
				log.String("mount", cs.mount),
				log.String("format", cs.format),
				log.Int("kv_version", cs.kvVersion),
				log.String("key", cs.key),
				log.String("path", cs.path),
				log.Err(err))
			return nil, nil
		}
		return nil, err
	}

	c.watch.updateBaseline(cs, fingerprint(data))

	if data == nil {
		if optional {
			log.Warn(ctx, starterTag, "skip optional config secret not found",
				log.String("address", cs.address),
				log.String("mount", cs.mount),
				log.String("format", cs.format),
				log.Int("kv_version", cs.kvVersion),
				log.String("key", cs.key),
				log.String("path", cs.path))
			return nil, nil
		}
		err := errutil.Explain(nil, "vault secret %s/%s not found", cs.mount, cs.path)
		log.Error(ctx, starterTag, err, "vault secret not found",
			log.String("address", cs.address),
			log.String("mount", cs.mount),
			log.String("format", cs.format),
			log.Int("kv_version", cs.kvVersion),
			log.String("key", cs.key),
			log.String("path", cs.path))
		return nil, err
	}

	props, err := toProperties(cs, data)
	if err != nil {
		return nil, err
	}
	log.Info(ctx, starterTag, "load vault config success",
		log.String("address", cs.address),
		log.String("mount", cs.mount),
		log.String("format", cs.format),
		log.Int("kv_version", cs.kvVersion),
		log.String("key", cs.key),
		log.String("path", cs.path))
	return props, nil
}

// readSecret fetches the raw KV data map for the source. The source's
// timeoutMs bounds the read and is honored on shutdown: cancelling the parent
// context aborts an in-flight poll.
func (c *vaultCtrl) readSecret(ctx context.Context, cli vaultClient, cs configSource) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(cs.timeoutMs)*time.Millisecond)
	defer cancel()

	var (
		secret *api.KVSecret
		err    error
	)
	if cs.kvVersion == 2 {
		secret, err = cli.KVv2(cs.mount).Get(ctx, cs.path)
	} else {
		secret, err = cli.KVv1(cs.mount).Get(ctx, cs.path)
	}
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, errutil.Explain(err, "read vault secret %s/%s failed", cs.mount, cs.path)
	}
	if secret == nil {
		return nil, nil
	}
	return secret.Data, nil
}

// isNotFound reports whether the error indicates a missing secret.
func isNotFound(err error) bool {
	var respErr *api.ResponseError
	if errors.As(err, &respErr) {
		return respErr.StatusCode == 404
	}
	return strings.Contains(err.Error(), "404")
}

// toProperties turns the raw KV data map into a flattened property map.
func toProperties(cs configSource, data map[string]any) (map[string]string, error) {
	if cs.key != "" {
		raw, ok := data[cs.key]
		if !ok {
			return nil, errutil.Explain(nil, "vault secret %s/%s has no field %q", cs.mount, cs.path, cs.key)
		}
		s, ok := raw.(string)
		if !ok {
			return nil, errutil.Explain(nil, "vault field %q is not a string document", cs.key)
		}
		m, err := reader.Read(cs.format, []byte(s))
		if err != nil {
			return nil, errutil.Explain(err, "parse vault field %q as %s failed", cs.key, cs.format)
		}
		return withPrefix(cs.prefix, flatten.Flatten(m)), nil
	}
	return withPrefix(cs.prefix, flatten.Flatten(data)), nil
}

// withPrefix prepends prefix (plus a dot) to every key when prefix is non-empty.
func withPrefix(prefix string, m map[string]string) map[string]string {
	if prefix == "" {
		return m
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[prefix+"."+k] = v
	}
	return out
}
