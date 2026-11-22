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

package StarterHertz

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/hertz-contrib/cors"
	"github.com/hertz-contrib/gzip"
	"github.com/hertz-contrib/requestid"
	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	observability "go-spring.org/cloud/governance/dataplane/inbound/observe"
	"go-spring.org/cloud/propagate"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// accessLogTag categorizes the structured access records emitted by the
// starter's AccessLog middleware (registered as the "_app_hertz_access" tag).
var accessLogTag = log.RegisterAppTag("hertz", "access")

// requestIDCtxKey is the context key under which the RequestID middleware
// stores the request id on the request context, so business code and the log
// package's FieldsFromContext hook can correlate logs to a request.
type requestIDCtxKey struct{}

// RequestIDFromContext returns the request id propagated by the starter's
// RequestID middleware, or "" when none is present. Pair it with the log
// package's FieldsFromContext hook to stamp the id onto every business log:
//
//	log.FieldsFromContext = func(ctx context.Context) []log.Field {
//	    if rid := StarterHertz.RequestIDFromContext(ctx); rid != "" {
//	        return []log.Field{log.String("request_id", rid)}
//	    }
//	    return nil
//	}
func RequestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDCtxKey{}).(string); ok {
		return v
	}
	return ""
}

// applyMiddlewares installs the enabled built-in middlewares onto the engine in
// a fixed, safe order, all before the application's RouterRegister runs:
//
//	Recovery -> RequestID -> Tracing -> Metrics -> AccessLog -> SecureHeaders -> CORS -> Gzip
//
// Recovery is outermost so it catches panics from every later layer; RequestID
// runs before AccessLog so each access record carries the request id; Tracing
// wraps Metrics and AccessLog so every span captures timing and attributes from
// both; AccessLog wraps the policy middlewares so short-circuit responses (204,
// 403) are still logged. Body limiting is handled by the engine option
// WithMaxRequestBodySize, not a middleware, so an over-limit 413 is likewise
// logged.
func applyMiddlewares(h *server.Hertz, cfg Config, runtime *governance.Runtime, prop traffic.Propagator, obs Observer) error {
	mw := cfg.Middleware

	// LoadTest identification is outermost of all so the marker is on the
	// request context before Recovery, RequestID or any handler runs, letting
	// every downstream layer branch on `traffic.IsLoadTest`. A
	// single header lookup; off when disabled.
	if mw.LoadTest.Enabled {
		h.Use(LoadTest(prop))
	}
	if mw.Recovery.Enabled {
		// Starter-owned recover (see recover.go): hertz's recovery middleware
		// semantics, plus reporting through the shared goutil panic chain so
		// the structured log bridge sees it.
		h.Use(Recover())
	}
	if mw.RequestID.Enabled {
		h.Use(requestid.New())
		h.Use(propagateRequestID)
	}
	if mw.Tracing.Enabled {
		h.Use(tracingMiddleware())
	}
	if mw.Metrics.Enabled && obs != nil {
		metrics, err := obs.Metrics()
		if err != nil {
			return err
		}
		h.Use(metrics)
	}
	if mw.AccessLog.Enabled {
		h.Use(accessLog(accessLogSkipSet(cfg)))
	}
	if mw.SecureHeaders.Enabled {
		h.Use(secureHeaders(mw.SecureHeaders, cfg.TLS.Enabled))
	}
	if mw.CORS.Enabled {
		corsHandler, err := corsMiddleware(mw.CORS)
		if err != nil {
			return errutil.Explain(err, "hertz: invalid cors config")
		}
		h.Use(corsHandler)
	}
	if mw.Gzip.Enabled {
		h.Use(gzip.Gzip(mw.Gzip.Level))
	}
	// Inbound governance (rate limit / bulkhead / fault) is innermost, so the
	// resulting 429/503 is still logged by AccessLog. A nil center is the standalone
	// case: governance is not imported, so nothing is installed.
	if runtime != nil {
		in, err := runtime.InboundFor("hertz", label.ServiceLabel("hertz", cfg.Addr))
		if err != nil {
			return errutil.Explain(err, "hertz: inbound governance")
		}
		h.Use(buildServerPolicy(in, prop))
	}
	return nil
}

// buildServerPolicy builds the inbound governance middleware. It drives the
// admission's Admit/Done pair and maps a refusal to 429 (rate limit / bulkhead) or
// 503 (injected fault).
func buildServerPolicy(in *inbound.Inbound, prop traffic.Propagator) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		op := observability.NewServerOperation(ctx, prop, actionName(c))
		// hertz owns its own http.server.* metrics, span and access log; the
		// governance layer keeps its admission signals and stays out of the
		// request family.
		op.Observe = observability.ServerObserve{
			Metric: observability.ServerMetric{Disabled: true},
			Log:    observability.ServerLog{QuietSuccess: true},
		}
		err := in.Run(ctx, op, func(ctx context.Context) error {
			c.Next(ctx)
			if c.Response.StatusCode() >= 500 {
				return errHTTP5xx{code: c.Response.StatusCode()}
			}
			return nil
		})
		if err != nil {
			var ref *inbound.Refusal
			if errors.As(err, &ref) && !c.Response.IsBodyStream() && c.Response.StatusCode() == 0 {
				status := httpStatusFor(ref)
				if ref.Verdict() == admission.VerdictFaultInjected {
					if body := ref.Fault().Body; body != "" {
						if ct := ref.Fault().ContentType; ct != "" {
							c.SetContentType(ct)
						}
						c.String(status, body)
						return
					}
				}
				c.AbortWithStatus(status)
			}
		}
	}
}

// httpStatusFor maps an inbound refusal to the HTTP status a client can act on:
// rate/bulkhead rejections are 429; an injected fault answers with the status
// the rule declared.
func httpStatusFor(ref *inbound.Refusal) int {
	if ref.Verdict() == admission.VerdictFaultInjected {
		if s := ref.Fault().Status; s != 0 {
			return s
		}
		return http.StatusServiceUnavailable
	}
	return http.StatusTooManyRequests
}

// errHTTP5xx is the failure signal a handler-emitted 5xx carries into the
// request record and the span status.
type errHTTP5xx struct{ code int }

func (e errHTTP5xx) Error() string { return fmt.Sprintf("http: server returned %d", e.code) }

// actionName names the inbound request for admission and the fault rules: the
// entrance ("hertz") plus the interface being invoked, in the "METHOD /path"
// form an interface-precise rule needs. The route TEMPLATE is preferred over the
// concrete URL, so a rule names the endpoint rather than one instance of it.
func actionName(c *app.RequestContext) string {
	action := string(c.Method())
	if route := c.FullPath(); route != "" {
		action += " " + route
	} else {
		action += " " + string(c.Path())
	}
	return action
}

// accessLogSkipSet builds the set of paths the access log should not record. It
// merges the operator-configured skip list with the health endpoint path, so
// liveness/readiness probes never flood the log.
func accessLogSkipSet(cfg Config) map[string]struct{} {
	skip := make(map[string]struct{}, len(cfg.Middleware.AccessLog.SkipPaths)+1)
	for _, p := range cfg.Middleware.AccessLog.SkipPaths {
		skip[p] = struct{}{}
	}
	if cfg.Health.Enabled && cfg.Health.Path != "" {
		skip[cfg.Health.Path] = struct{}{}
	}
	return skip
}

// LoadTest installs the inbound load-test traffic identification middleware.
// When the incoming request carries the configured marker header (default
// X-Traffic) it tags the request context, so handlers and outbound clients can
// recognise synthetic load through `traffic.IsLoadTest`. It is the
// inbound companion to cloud/traffic's outbound injection: together
// they let a load-test flag ride an HTTP hop end to end. An empty header falls
// back to the propagator.s own header name.
// Without the marker it is a no-op. Hertz stores headers as []byte; Peek returns
// the raw value.
func LoadTest(prop traffic.Propagator) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		// Hertz stores header names and values as []byte; VisitAll walks them
		// into the seam's string multi-map.
		h := propagate.MultiMap{}
		c.Request.Header.VisitAll(func(k, v []byte) {
			h[string(k)] = append(h[string(k)], string(v))
		})
		ctx = prop.Extract(ctx, h)
		c.Next(ctx)
	}
}

// propagateRequestID copies the id set by hertz-contrib/requestid onto the
// request context so downstream handlers and the project log package can read
// it. The id is already on the response header by the time this runs.
func propagateRequestID(ctx context.Context, c *app.RequestContext) {
	if rid := requestid.Get(c); rid != "" {
		ctx = context.WithValue(ctx, requestIDCtxKey{}, rid)
	}
	c.Next(ctx)
}

// accessLog emits one structured record per request via the project log package.
// The level follows the response status: Warn for 4xx, Error for 5xx, Info
// otherwise, so failures stand out without filtering.
func accessLog(skip map[string]struct{}) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		start := time.Now()
		c.Next(ctx)

		path := string(c.URI().Path())
		if _, ok := skip[path]; ok {
			return
		}

		fields := []log.Field{
			log.String("http.request.method", string(c.Method())),
			log.String("url.path", path),
			log.Int("http.response.status_code", c.Response.StatusCode()),
			log.Int("size", len(c.Response.Body())),
			log.String("ip", c.ClientIP()),
			log.Float("duration_ms", float64(time.Since(start).Nanoseconds())/1e6),
		}
		if rid := requestid.Get(c); rid != "" {
			fields = append(fields, log.String("request_id", rid))
		}

		switch status := c.Response.StatusCode(); {
		case status >= http.StatusInternalServerError:
			err := errutil.Explain(nil, "upstream returned status %d", status)
			log.Error(ctx, accessLogTag, err, "access denied by upstream", fields...)
		case status >= http.StatusBadRequest:
			log.Warn(ctx, accessLogTag, "upstream returned client error status", fields...)
		default:
			log.Info(ctx, accessLogTag, "access log", fields...)
		}
	}
}

// secureHeaders sets a small, safe set of response headers. It is self-implemented
// rather than using hertz-contrib/secure, whose defaults (a 10-year HSTS plus an
// SSL redirect) conflict with the starter's safe-by-default stance. HSTS is
// emitted only when TLS is enabled, the operator opts in, and a max-age is set.
func secureHeaders(cfg SecureHeadersConfig, tlsEnabled bool) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Response.Header.Set("X-Content-Type-Options", "nosniff")
		c.Response.Header.Set("X-Frame-Options", "DENY")
		c.Response.Header.Set("Referrer-Policy", "no-referrer")

		if cfg.HSTS.Enabled && tlsEnabled && cfg.HSTS.MaxAge > 0 {
			v := "max-age=" + strconv.FormatInt(int64(cfg.HSTS.MaxAge.Seconds()), 10)
			if cfg.HSTS.IncludeSubDomains {
				v += "; includeSubDomains"
			}
			if cfg.HSTS.Preload {
				v += "; preload"
			}
			c.Response.Header.Set("Strict-Transport-Security", v)
		}
		c.Next(ctx)
	}
}

// corsMiddleware builds a hertz-contrib/cors handler from the starter config,
// validating up front so a misconfigured policy fails the server at startup
// with a clear error rather than panicking inside hertz-contrib.
func corsMiddleware(cfg CORSConfig) (app.HandlerFunc, error) {
	c := cors.Config{
		AllowAllOrigins:  cfg.AllowAllOrigins,
		AllowOrigins:     cfg.AllowedOrigins,
		AllowMethods:     cfg.AllowedMethods,
		AllowHeaders:     cfg.AllowedHeaders,
		ExposeHeaders:    cfg.ExposeHeaders,
		AllowCredentials: cfg.AllowCredentials,
		MaxAge:           cfg.MaxAge,
	}
	if len(c.AllowMethods) == 0 {
		c.AllowMethods = []string{
			http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch,
			http.MethodDelete, http.MethodHead, http.MethodOptions,
		}
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return cors.New(c), nil
}
