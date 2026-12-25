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

// Package StarterAdminUI is the "Spring Boot Admin equivalent" for Go-Spring:
// a lightweight, self-contained HTML dashboard that periodically polls the
// starter-actuator endpoints (/health, /readiness, /startup, /info, /components)
// of a configured list of application instances and renders an aggregated status
// table.
//
// It is deliberately narrow in scope. In a Kubernetes deployment the standard
// aggregate-monitoring story is Prometheus + Grafana (see
// starter/starter-dubbo/examples/observability-stack in this repo) — that path gives history, alerting, and rich dashboards, and
// is the recommended default. This starter targets the case where that stack
// is unavailable or overkill: on-prem clusters without Prometheus, ad-hoc
// bring-up of a new environment, or quick local inspection of a handful of
// pods. Framing it in the spirit of "equivalent effect via idiomatic Go" — not
// a feature-for-feature reimplementation of Spring Boot Admin — the dashboard
// is one HTML page, one poller goroutine, zero third-party dependencies.
//
// Form: Server. The starter self-hosts its own HTTP listener on a dedicated
// port (activated by spring.admin-ui.addr) and exports a gs.Server bean; it
// participates in the framework's ready signal and graceful shutdown just like
// starter-actuator and starter-pprof. See starter/DESIGN_CN.md §2.1.
package StarterAdminUI

import (
	"context"
	"encoding/json"
	"html/template"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"go-spring.org/cloud/security"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// maxResponseBytes caps how much of a polled endpoint's response body getJSON
// will decode so a misconfigured target cannot exhaust memory.
const maxResponseBytes = 1 << 20 // 1 MiB

// endpointsPerInstance is the number of actuator endpoints polled per instance.
const endpointsPerInstance = 5

// dashboardTpl is parsed once from the embedded compile-time template constant.
var dashboardTpl = template.Must(template.New("dashboard").Funcs(templateFuncs).Parse(dashboardTemplate))

func init() {
	starter.Component("admin-ui",
		starter.Kind("admin-ui"),
		starter.Claims("${spring.admin-ui}", ""),
		starter.Config[Config](),
	)

	// Register the Admin UI as a distinct gs.Server so it coexists with the
	// main HTTP server, the actuator, and pprof. Activation follows the
	// starter-actuator contract: enabled defaults to true (opts OUT), while
	// spring.admin-ui.addr must be configured (opts IN).
	gs.Provide(NewServer, gs.TagArg("${spring.admin-ui}")).
		Name("adminUIServer").
		Condition(gs.And(
			gs.OnProperty("spring.admin-ui.enabled").HavingValue("true").MatchIfMissing(),
			gs.OnProperty("spring.admin-ui.addr"),
		)).
		As[gs.Server]()
}

// Server serves the Admin UI dashboard and drives the background poller.
type Server struct {
	cfg    Config
	svr    *http.Server
	client *http.Client

	// stopCancel cancels the poller context immediately on Stop() so in-flight
	// polls abort rather than waiting for their per-request timeouts.
	stopCancel context.CancelFunc
	// done is closed by the poller when it has exited, so Stop() can wait.
	done chan struct{}

	// mu guards snapshot and polledAt. The HTTP handler reads them; the poller
	// writes them. The read path never blocks on a live poll — a stale snapshot
	// beats a slow page load.
	mu       sync.RWMutex
	snapshot []instanceStatus
	polledAt time.Time
}

// NewServer assembles an Admin UI server from its validated configuration.
func NewServer(cfg Config) *Server {
	// One HTTP client shared across polls: connection reuse matters when the
	// same actuators are polled every Interval. The per-request timeout is
	// enforced through context, not Client.Timeout, so shutdown cancels
	// in-flight sweeps cleanly.
	maxIdle := len(cfg.Instances) * endpointsPerInstance
	if maxIdle == 0 {
		maxIdle = endpointsPerInstance
	}
	return &Server{
		cfg: cfg,
		client: &http.Client{
			Transport: &http.Transport{
				MaxIdleConns:        maxIdle,
				MaxIdleConnsPerHost: endpointsPerInstance,
				IdleConnTimeout:     90 * time.Second,
			},
		},
	}
}

// Run binds the listener, seeds the initial snapshot, starts the poller, and
// serves the dashboard.
//
// The order matters: bind first (so a port conflict fails fast during
// startup, before the readiness barrier), then TriggerAndWait (so the app
// can proceed past its own readiness), then Serve. Once Serve returns
// gracefully via Stop, ErrServerClosed is swallowed.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return errutil.Explain(err, "admin-ui: failed to listen on %s", s.cfg.Addr)
	}

	pollCtx, cancel := context.WithCancel(ctx)
	s.stopCancel = cancel
	s.done = make(chan struct{})

	// Seed the snapshot synchronously so the first page load — which may arrive
	// before the first tick — shows real data rather than an empty table.
	// Endpoints per instance run concurrently, so this is bounded by one Timeout.
	seedCtx, seedCancel := context.WithTimeout(pollCtx, s.cfg.Timeout)
	s.refresh(seedCtx)
	seedCancel()

	s.svr = &http.Server{
		Handler:           s.newHandler(ctx),
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Trigger readiness (participate in the aggregate) but do NOT block on
	// the returned channel: the dashboard should be reachable during startup
	// so operators can watch the transition, just like the actuator.
	_ = sig.TriggerAndWait()

	go s.pollLoop(pollCtx)

	err = s.svr.Serve(ln)
	cancel()
	<-s.done
	s.client.CloseIdleConnections()
	if errutil.IsServerClosed(err) {
		return nil
	}
	return errutil.Explain(err, "admin-ui: failed to serve on %s", s.cfg.Addr)
}

// Stop cancels any in-flight poll, waits for the poller to exit (bounded by
// ctx), and shuts the HTTP server down gracefully.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "admin-ui server shutting down")
	if s.stopCancel != nil {
		s.stopCancel()
	}
	if s.done != nil {
		select {
		case <-s.done:
		case <-ctx.Done():
		}
	}
	if s.svr == nil {
		return nil
	}
	return s.svr.Shutdown(ctx)
}

// pollLoop refreshes the snapshot on a fixed cadence until ctx is canceled.
// Each refresh runs on a context capped at one Interval so a slow set of
// instances never lets consecutive sweeps overlap.
func (s *Server) pollLoop(ctx context.Context) {
	defer close(s.done)

	interval := s.cfg.Interval
	t := time.NewTicker(interval)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			sweepCtx, cancel := context.WithTimeout(ctx, interval)
			s.refresh(sweepCtx)
			cancel()
		}
	}
}

// refresh polls every configured instance in parallel and publishes the result
// atomically as the new snapshot. Unreachable instances show up as DOWN with
// their error message rather than blocking or failing the dashboard.
func (s *Server) refresh(ctx context.Context) {
	instances := s.cfg.Instances
	timeout := s.cfg.Timeout

	results := make([]instanceStatus, len(instances))
	var wg sync.WaitGroup
	for i, base := range instances {
		wg.Go(func() {
			results[i] = s.pollOne(ctx, base, timeout)
		})
	}
	wg.Wait()

	// Stable order so the table doesn't shuffle between refreshes. Sort by
	// base URL because that's what the operator identifies rows by.
	sort.Slice(results, func(i, j int) bool { return results[i].Base < results[j].Base })

	s.mu.Lock()
	s.snapshot = results
	s.polledAt = time.Now()
	s.mu.Unlock()
}

// instanceStatus is the per-row payload the template and the JSON API render.
// It intentionally flattens the actuator response into UI-friendly primitives —
// the actuator's shape is authoritative but noisy for a compact table.
type instanceStatus struct {
	Base       string            `json:"base"`
	Health     string            `json:"health"`
	Readiness  string            `json:"readiness"`
	Startup    string            `json:"startup"`
	Components []componentStatus `json:"components,omitempty"`
	Catalog    []catalogEntry    `json:"catalog,omitempty"`
	GoVersion  string            `json:"go,omitempty"`
	Module     string            `json:"module,omitempty"`
	Version    string            `json:"version,omitempty"`
	Revision   string            `json:"revision,omitempty"`
	BuildTime  string            `json:"build_time,omitempty"`
	Error      string            `json:"error,omitempty"`
}

// componentStatus mirrors the per-indicator entry returned by /readiness.
type componentStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// catalogEntry is one starter.Component declaration reported by the target's
// /components endpoint. It is the declared catalog, distinct from the runtime
// readiness indicators above.
type catalogEntry struct {
	Name   string   `json:"name"`
	Kind   string   `json:"kind,omitempty"`
	Claims []string `json:"claims,omitempty"`
}

// pollOne fetches the five actuator endpoints for a single instance in
// parallel. Each call is independent — a broken /info doesn't mask a working
// /health — and concurrency keeps worst-case latency at one Timeout rather than
// 5*Timeout when an instance is unreachable.
func (s *Server) pollOne(ctx context.Context, base string, timeout time.Duration) instanceStatus {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	out := instanceStatus{Base: base}

	var (
		healthBody, readyBody, startupBody, infoBody, compBody map[string]any
		healthErr, readyErr, startupErr, infoErr, compErr      error
	)

	var wg sync.WaitGroup
	fetch := func(path string, probe bool, body *map[string]any, errOut *error) {
		wg.Go(func() {
			*body, *errOut = s.getJSON(ctx, base+path, timeout, probe)
		})
	}
	fetch("/health", true, &healthBody, &healthErr)
	fetch("/readiness", true, &readyBody, &readyErr)
	fetch("/startup", true, &startupBody, &startupErr)
	fetch("/info", false, &infoBody, &infoErr)
	fetch("/components", false, &compBody, &compErr)
	wg.Wait()

	// /health — liveness. Failure here is the primary unreachable signal.
	if healthErr != nil {
		out.Health = "DOWN"
		out.Error = healthErr.Error()
	} else {
		out.Health = statusOf(healthBody)
	}

	// /readiness — aggregate status plus per-indicator breakdown when present.
	if readyErr != nil {
		out.Readiness = "DOWN"
		if out.Error == "" {
			out.Error = "readiness: " + readyErr.Error()
		}
	} else {
		out.Readiness = statusOf(readyBody)
		if raw, ok := readyBody["components"].(map[string]any); ok {
			names := make([]string, 0, len(raw))
			for name := range raw {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				entry, _ := raw[name].(map[string]any)
				comp := componentStatus{Name: name, Status: statusOf(entry)}
				if e, _ := entry["error"].(string); e != "" {
					comp.Error = e
				}
				out.Components = append(out.Components, comp)
			}
		}
	}

	// /startup — signals startup-probe completion.
	if startupErr != nil {
		out.Startup = "DOWN"
	} else {
		out.Startup = statusOf(startupBody)
	}

	// /info — build metadata produced by starter-actuator (go, module, vcs).
	// Best-effort: an error here does not mark the instance down.
	if infoErr == nil {
		if v, ok := infoBody["go"].(string); ok {
			out.GoVersion = v
		}
		if m, ok := infoBody["module"].(map[string]any); ok {
			if v, ok := m["path"].(string); ok {
				out.Module = v
			}
			if v, ok := m["version"].(string); ok {
				out.Version = v
			}
		}
		if vcs, ok := infoBody["vcs"].(map[string]any); ok {
			if v, ok := vcs["vcs.revision"].(string); ok {
				out.Revision = v
			}
			if v, ok := vcs["vcs.time"].(string); ok {
				out.BuildTime = v
			}
		}
	}

	// /components — the starter.Component catalog. Best-effort like /info.
	if compErr == nil {
		if raw, ok := compBody["components"].([]any); ok {
			for _, item := range raw {
				m, _ := item.(map[string]any)
				name, _ := m["name"].(string)
				if name == "" {
					continue
				}
				e := catalogEntry{Name: name}
				e.Kind, _ = m["kind"].(string)
				if claims, ok := m["claims"].([]any); ok {
					for _, c := range claims {
						cm, _ := c.(map[string]any)
						prefix, _ := cm["prefix"].(string)
						if prefix == "" {
							continue
						}
						if backend, _ := cm["backend"].(string); backend != "" {
							e.Claims = append(e.Claims, prefix+" (backend="+backend+")")
						} else {
							e.Claims = append(e.Claims, prefix)
						}
					}
				}
				out.Catalog = append(out.Catalog, e)
			}
			sort.Slice(out.Catalog, func(i, j int) bool { return out.Catalog[i].Name < out.Catalog[j].Name })
		}
	}

	return out
}

// getJSON GETs targetURL with a per-request timeout derived from ctx and
// decodes the JSON object body. Probe endpoints accept 200 and 503 (actuator
// probes return 503 with a status body when DOWN or OUT_OF_SERVICE); other
// endpoints require 2xx. Unexpected status codes such as 401 or 404 are
// surfaced directly instead of being silently treated as UNKNOWN.
func (s *Server) getJSON(ctx context.Context, targetURL string, timeout time.Duration, probe bool) (map[string]any, error) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	if s.cfg.PollToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.cfg.PollToken)
	} else if s.cfg.PollUsername != "" {
		req.SetBasicAuth(s.cfg.PollUsername, s.cfg.PollPassword)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	if probe {
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusServiceUnavailable {
			return nil, errutil.Explain(nil, "HTTP %d from %s", resp.StatusCode, targetURL)
		}
	} else if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, errutil.Explain(nil, "HTTP %d from %s", resp.StatusCode, targetURL)
	}

	body := make(map[string]any)
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes))
	if err := dec.Decode(&body); err != nil {
		return nil, errutil.Explain(err, "decode %s (HTTP %d)", targetURL, resp.StatusCode)
	}
	return body, nil
}

// statusOf extracts the "status" field, returning "UNKNOWN" when missing or
// non-string.
func statusOf(body map[string]any) string {
	if body == nil {
		return "UNKNOWN"
	}
	if v, ok := body["status"].(string); ok && v != "" {
		return v
	}
	return "UNKNOWN"
}

// newHandler builds the HTTP handler for the dashboard and JSON API, wrapped
// with the configured authentication guard (spring.admin-ui.token or
// .username/.password). When no guard is configured and Addr binds a
// non-loopback interface, startup logs a warning: the dashboard aggregates
// operational detail (instance URLs, build revisions, component errors) that
// should not be readable off-host unauthenticated.
func (s *Server) newHandler(ctx context.Context) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleDashboard)
	mux.HandleFunc("GET /api/status", s.handleStatusJSON)

	guard := security.Guard{Token: s.cfg.Token, Username: s.cfg.Username, Password: s.cfg.Password}
	if !guard.Enabled() && !netutil.IsLoopback(s.cfg.Addr) {
		log.Warn(ctx, log.TagAppDef, "admin-ui server listening without authentication; set ${spring.admin-ui.token} or ${spring.admin-ui.username}/${spring.admin-ui.password}",
			log.String("addr", s.cfg.Addr))
	}
	return guard.Wrap(mux)
}

// rowState classifies an instance row for summary counters and row tinting.
func rowState(inst instanceStatus) string {
	if inst.Error != "" || strings.ToUpper(inst.Health) != "UP" {
		return "down"
	}
	switch strings.ToUpper(inst.Readiness) {
	case "DOWN", "OUT_OF_SERVICE":
		return "down"
	case "DEGRADED":
		return "degraded"
	}
	if strings.ToUpper(inst.Startup) != "UP" {
		return "degraded"
	}
	return "up"
}

// handleDashboard renders the aggregated view as HTML from the latest snapshot.
// It never blocks on a live poll: the poller is the only writer, this is a
// read-only view.
func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	snap := make([]instanceStatus, len(s.snapshot))
	copy(snap, s.snapshot)
	polled := s.polledAt
	s.mu.RUnlock()

	var upCount, degradedCount, downCount int
	for _, inst := range snap {
		switch rowState(inst) {
		case "up":
			upCount++
		case "degraded":
			degradedCount++
		default:
			downCount++
		}
	}

	polledText := "pending"
	if !polled.IsZero() {
		polledText = polled.Format(time.RFC3339)
	}

	refreshSec := max(int(s.cfg.Interval.Round(time.Second).Seconds()), 1)

	data := struct {
		Title         string
		Instances     []instanceStatus
		UpCount       int
		DegradedCount int
		DownCount     int
		PolledAt      string
		RefreshSec    int
	}{
		Title:         s.cfg.Title,
		Instances:     snap,
		UpCount:       upCount,
		DegradedCount: degradedCount,
		DownCount:     downCount,
		PolledAt:      polledText,
		RefreshSec:    refreshSec,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := dashboardTpl.Execute(w, data); err != nil {
		// Log-free path: writing HTML during rendering can fail if the client
		// hangs up, and that's not something to escalate.
		return
	}
}

// handleStatusJSON exposes the same snapshot as machine-readable JSON so
// scripts, health checkers, and simple integrations can consume it without
// scraping HTML.
func (s *Server) handleStatusJSON(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	snap := make([]instanceStatus, len(s.snapshot))
	copy(snap, s.snapshot)
	polled := s.polledAt
	s.mu.RUnlock()

	polledText := ""
	if !polled.IsZero() {
		polledText = polled.Format(time.RFC3339)
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(map[string]any{
		"polled_at": polledText,
		"instances": snap,
	})
}

// templateFuncs maps status strings and build revisions into compact display
// forms so the template stays declarative.
var templateFuncs = template.FuncMap{
	"statusClass": func(s string) string {
		switch strings.ToUpper(s) {
		case "UP":
			return "up"
		case "DEGRADED":
			return "degraded"
		case "DOWN":
			return "down"
		case "OUT_OF_SERVICE":
			return "oos"
		default:
			return "unknown"
		}
	},
	"rowClass": func(inst instanceStatus) string {
		switch rowState(inst) {
		case "down":
			return "row-down"
		case "degraded":
			return "row-degraded"
		default:
			return ""
		}
	},
	"shortRev": func(s string) string {
		if len(s) > 8 {
			return s[:8]
		}
		return s
	},
}

// dashboardTemplate is the whole UI. It is embedded as a Go string constant
// on purpose: the starter must be self-contained with no external assets and
// no CDN fetches, so an air-gapped deployment can run it unmodified. Layout
// choices favor legibility over polish — a single centered table with
// color-coded status pills is enough to spot a bad pod at a glance.
const dashboardTemplate = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta http-equiv="refresh" content="{{.RefreshSec}}">
<title>{{.Title}}</title>
<style>
 body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Helvetica, Arial, sans-serif;
        margin: 24px; background: #fafafa; color: #222; }
 h1 { margin: 0 0 4px 0; font-size: 20px; }
 .meta { color: #666; font-size: 12px; margin-bottom: 16px; }
 .sum-up { color: #2e7d32; font-weight: 600; }
 .sum-degraded { color: #b45309; font-weight: 600; }
 .sum-down { color: #c62828; font-weight: 600; }
 table { border-collapse: collapse; width: 100%; background: #fff;
         box-shadow: 0 1px 2px rgba(0,0,0,.06); }
 th, td { text-align: left; padding: 8px 12px; border-bottom: 1px solid #eee;
          vertical-align: top; font-size: 13px; }
 th { background: #f4f4f4; font-weight: 600; }
 tr.row-down { background: #fff5f5; }
 tr.row-degraded { background: #fffbeb; }
 .pill { display: inline-block; padding: 2px 8px; border-radius: 10px;
         font-size: 11px; font-weight: 600; color: #fff; }
 .pill.up { background: #2e7d32; }
 .pill.degraded { background: #b45309; }
 .pill.down { background: #c62828; }
 .pill.oos { background: #ef6c00; }
 .pill.unknown { background: #757575; }
 .components { margin: 4px 0 0 0; padding: 0; list-style: none; font-size: 12px; }
 .components li { margin: 2px 0; }
 .catalog summary { cursor: pointer; color: #444; font-size: 12px; }
 .build { color: #555; font-size: 12px; }
 .empty { padding: 24px; text-align: center; color: #888; }
</style>
</head>
<body>
<h1>{{.Title}}</h1>
<div class="meta">
 {{if .Instances}}{{len .Instances}} instances · <span class="sum-up">{{.UpCount}} UP</span>{{if .DegradedCount}} · <span class="sum-degraded">{{.DegradedCount}} DEGRADED</span>{{end}}{{if .DownCount}} · <span class="sum-down">{{.DownCount}} DOWN</span>{{end}} — {{end}}last polled: {{.PolledAt}} — auto-refresh every {{.RefreshSec}}s
</div>
{{if .Instances}}
<table>
 <thead>
  <tr>
   <th>Instance</th>
   <th>Health</th>
   <th>Readiness</th>
   <th>Startup</th>
   <th>Readiness indicators</th>
   <th>Declared components</th>
   <th>Build</th>
  </tr>
 </thead>
 <tbody>
 {{range .Instances}}
  <tr{{with rowClass .}} class="{{.}}"{{end}}>
   <td><code>{{.Base}}</code>{{if .Error}}<div class="build">error: {{.Error}}</div>{{end}}</td>
   <td><span class="pill {{.Health | statusClass}}">{{.Health}}</span></td>
   <td><span class="pill {{.Readiness | statusClass}}">{{.Readiness}}</span></td>
   <td><span class="pill {{.Startup | statusClass}}">{{.Startup}}</span></td>
   <td>
    {{if .Components}}
    <ul class="components">
    {{range .Components}}
     <li><span class="pill {{.Status | statusClass}}">{{.Status}}</span> {{.Name}}{{if .Error}} — {{.Error}}{{end}}</li>
    {{end}}
    </ul>
    {{else}}<span class="build">—</span>{{end}}
   </td>
   <td>
    {{if .Catalog}}
    <details class="catalog">
     <summary>{{len .Catalog}} components</summary>
     <ul class="components">
     {{range .Catalog}}
      <li><strong>{{.Name}}</strong>{{if .Kind}} · {{.Kind}}{{end}}{{if .Claims}}<div class="build">{{range .Claims}}{{.}} {{end}}</div>{{end}}</li>
     {{end}}
     </ul>
    </details>
    {{else}}<span class="build">—</span>{{end}}
   </td>
   <td class="build">
    {{if .Module}}<div>{{.Module}} {{.Version}}</div>{{end}}
    {{if .Revision}}<div title="{{.Revision}}">rev: {{.Revision | shortRev}}</div>{{end}}
    {{if .BuildTime}}<div>time: {{.BuildTime}}</div>{{end}}
    {{if .GoVersion}}<div>go: {{.GoVersion}}</div>{{end}}
   </td>
  </tr>
 {{end}}
 </tbody>
</table>
{{else}}
<div class="empty">No instances configured. Set <code>spring.admin-ui.instances</code> to a list of actuator base URLs (e.g. <code>http://10.0.0.1:9370</code>).</div>
{{end}}
</body>
</html>
`
