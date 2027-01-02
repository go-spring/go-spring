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

// executor.go is the executor core: the callback HTTP server (gs.Server) that
// serves the admin's /run /beat /idleBeat /kill /log endpoints, and the
// handler registry the app populates. Task functions run on goroutines with a
// cancellable context so /kill can interrupt a long task; a panic in a task
// is recovered through the shared goutil panic chain.

package StarterXXLJob

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"go-spring.org/cloud/actuator/health"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
)

// TaskFunc is one registered xxl-job handler: it runs the job with the raw
// parameter string and returns an error to report failure. Returning nil
// reports success.
type TaskFunc func(ctx context.Context, param string) error

// Executor is the executor bean. It embeds the handler registry and callback
// server; the admin triggers it via /run, keeps it honest via /beat, asks
// whether it is idle via /idleBeat, interrupts via /kill, and reads task logs
// via /log.
type Executor struct {
	cfg Config
	// instanceName is the instance name under "${spring.xxljob}" — used for the
	// health.Indicator name (matching the bean name, like sibling starters).
	instanceName string
	registry     map[string]TaskFunc
	// admin is the client every outbound call goes through: to the admin
	// (registry, heartbeat, callback, de-registration), and to the executor's
	// own callback server for the health probe. Its transport is the executor's
	// own clone of the default transport, carrying the tls block when it is on,
	// and every call is bounded by [adminTimeout].
	admin *http.Client

	mu      sync.Mutex
	running map[int64][]*runEntry // jobId -> running runs, for /kill & /idleBeat

	// Registration loop state, guarded by mu: regStop closes to end the
	// heartbeat loop, regDone closes when it has exited. stopped is set by
	// Stop so a Run racing a shutdown does not start a new loop.
	regStop chan struct{}
	regDone chan struct{}
	stopped bool

	srv       *http.Server
	listening atomic.Bool
	ip        string // this host's outbound address, for registration

	// baseCtx is the executor's lifetime context (the application ctx), parent
	// of every triggered job's cancellation scope.
	baseCtx context.Context
}

// RegisterHandler registers fn under handler name. It must be called before
// the executor starts serving (names are fixed once the callback server is
// up).
func (e *Executor) RegisterHandler(name string, fn TaskFunc) {
	e.mu.Lock()
	e.registry[name] = fn
	e.mu.Unlock()
}

// adminTimeout bounds every call the executor's admin client makes, so an
// admin that stops answering cannot stall the registry loop, and with it
// Stop. A deadline the caller passes in ctx still wins when it is shorter.
var adminTimeout = 10 * time.Second

// newExecutor builds the executor with the handler registry and callback
// server routes.
func newExecutor(ctx context.Context, name string, c Config) (*Executor, error) {
	tr, err := c.TLS.BuildClientTransport()
	if err != nil {
		return nil, errutil.Explain(err, "xxljob: build tls")
	}
	if tr == nil {
		// The executor owns its pool: net/http's default transport, cloned,
		// instead of the process-global one shared with everybody else.
		tr = http.DefaultTransport.(*http.Transport).Clone()
	}
	e := &Executor{
		cfg:          c,
		instanceName: name,
		registry:     map[string]TaskFunc{},
		running:      map[int64][]*runEntry{},
		admin:        &http.Client{Timeout: adminTimeout, Transport: tr},
	}
	if ctx != nil {
		e.baseCtx = ctx
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/run", e.handleRun)
	mux.HandleFunc("/beat", e.handleBeat)
	mux.HandleFunc("/idleBeat", e.handleIdleBeat)
	mux.HandleFunc("/kill", e.handleKill)
	mux.HandleFunc("/log", e.handleLog)
	e.srv = &http.Server{
		Addr:              fmt.Sprintf(":%d", c.Port),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	return e, nil
}

// Run implements gs.Server: wait for the ready signal like every server, then
// register with the admin and serve callbacks until Stop shuts the callback
// server down.
func (e *Executor) Run(ctx context.Context, sig gs.ReadySignal) error {
	if err := e.prepare(); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", e.srv.Addr)
	if err != nil {
		return err
	}
	e.listening.Store(true)
	defer e.listening.Store(false)
	<-sig.TriggerAndWait()
	// The admin may dispatch a job as soon as the executor is registered, so
	// registration waits for the ready signal like serving does. When Stop has
	// already run, no loop starts and Serve returns at once, because the
	// callback server has been shut down.
	e.startRegistry(ctx)
	err = e.srv.Serve(ln)
	if errutil.IsServerClosed(err) {
		return nil
	}
	return err
}

// Stop is the single shutdown point (the kernel calls it on every gs.Server,
// whether or not Run reached serving): end the registration loop, de-register
// from the admin under a bounded timeout, cancel every running task, then
// drain the callback server.
func (e *Executor) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "xxl-job executor shutting down")
	registered := e.stopRegistry()
	if registered {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := e.registryRemove(rctx); err != nil {
			log.Warn(rctx, log.TagAppDef, "xxl-job deregistration failed", log.Err(err))
		}
	}
	e.cancelRunning()
	e.admin.CloseIdleConnections()
	return e.srv.Shutdown(ctx)
}

// cancelRunning cancels every task currently tracked as running.
func (e *Executor) cancelRunning() {
	e.mu.Lock()
	var cancels []context.CancelFunc
	for _, list := range e.running {
		for _, entry := range list {
			cancels = append(cancels, entry.cancel)
		}
	}
	e.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// prepare resolves the outbound IP (for registration) and ensures the log dir
// exists.
func (e *Executor) prepare() error {
	ip, err := outboundIP()
	if err != nil {
		return err
	}
	e.ip = ip
	return ensureLogDir(e.cfg.LogDir)
}

// runEntry is one running task, tracked under its jobId so /kill and
// /idleBeat can find it.
type runEntry struct {
	cancel context.CancelFunc
}

// trackRunning records a running task under its jobId. The admin addresses
// running jobs by jobId (/kill, /idleBeat), NOT by the per-trigger logId, so
// the running table is keyed by jobId; logId is only used for the /log and
// /api/callback paths.
func (e *Executor) trackRunning(jobID int, cancel context.CancelFunc) *runEntry {
	entry := &runEntry{cancel: cancel}
	e.mu.Lock()
	e.running[int64(jobID)] = append(e.running[int64(jobID)], entry)
	e.mu.Unlock()
	return entry
}

// untrackRunning removes one finished run of a job, dropping the map entry
// when the last run is gone.
func (e *Executor) untrackRunning(jobID int, entry *runEntry) {
	e.mu.Lock()
	list := e.running[int64(jobID)]
	for i, en := range list {
		if en == entry {
			list = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(e.running, int64(jobID))
	} else {
		e.running[int64(jobID)] = list
	}
	e.mu.Unlock()
}

// handleRun runs a task in a new goroutine and returns immediately; the task
// posts its completion back to the admin via /api/callback (see registry.go).
func (e *Executor) handleRun(w http.ResponseWriter, r *http.Request) {
	var p TriggerParam
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeTriggerResponse(w, 500, "bad trigger param")
		return
	}
	fn, ok := e.registry[p.ExecutorHandler]
	if !ok {
		writeTriggerResponse(w, 500, "no handler registered for "+p.ExecutorHandler)
		return
	}
	ctx, cancel := context.WithCancel(e.baseCtx)
	entry := e.trackRunning(p.JobID, cancel)

	goutil.Go(ctx, func(ctx context.Context) {
		defer func() {
			e.untrackRunning(p.JobID, entry)
			cancel()
		}()
		err := goutil.SafeRun(ctx, func(ctx context.Context) error {
			return fn(ctx, p.ExecutorParams)
		})
		res := handlerResult{code: 200}
		if err != nil {
			res.code = 500
			res.msg = err.Error()
		}
		// Report through a context that survives a /kill cancellation, so the
		// admin still gets the failure callback for a killed job.
		cbCtx, cbCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cbCancel()
		if err := e.callback(cbCtx, p.LogID, p.LogDateTime, res); err != nil {
			log.Error(cbCtx, log.TagAppDef, err, "xxl-job callback failed")
		}
	}, goutil.InheritCancel)
	writeTriggerResponse(w, 200, "")
}

// handleBeat answers "are you alive".
func (e *Executor) handleBeat(w http.ResponseWriter, _ *http.Request) {
	writeTriggerResponse(w, 200, "")
}

// handleIdleBeat answers "are you idle" — the admin uses this for
// block-strategy decisions (SERIAL_EXECUTION etc). The admin POSTs an
// IdleBeatParam JSON body keyed by jobId (not logId).
func (e *Executor) handleIdleBeat(w http.ResponseWriter, r *http.Request) {
	var p IdleBeatParam
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeTriggerResponse(w, 500, "bad idleBeat param")
		return
	}
	e.mu.Lock()
	_, running := e.running[p.JobID]
	e.mu.Unlock()
	if running {
		writeTriggerResponse(w, 500, "job running")
		return
	}
	writeTriggerResponse(w, 200, "")
}

// handleKill cancels a running task's context. The admin POSTs a KillParam
// JSON body keyed by jobId, so the running table is looked up by jobId —
// logId differs per trigger and would never match.
func (e *Executor) handleKill(w http.ResponseWriter, r *http.Request) {
	var p KillParam
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeTriggerResponse(w, 500, "bad kill param")
		return
	}
	e.mu.Lock()
	list := append([]*runEntry(nil), e.running[p.JobID]...)
	e.mu.Unlock()
	if len(list) > 0 {
		for _, entry := range list {
			entry.cancel()
		}
		writeTriggerResponse(w, 200, "")
		return
	}
	writeTriggerResponse(w, 500, "job not running")
}

// handleLog serves the task log file back to the admin.
func (e *Executor) handleLog(w http.ResponseWriter, r *http.Request) {
	logID := r.URL.Query().Get("logId")
	fromLine, _ := strconv.Atoi(r.URL.Query().Get("fromLineNum"))
	content, toLine, end, err := readLog(e.cfg.LogDir, logID, fromLine)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(LogResult{
		FromLineNum: fromLine, ToLineNum: toLine, LogContent: content, IsEnd: end,
	})
}

// callback POSTs the task outcome to the admin's /api/callback. The official
// admin expects a JSON array of HandleCallbackParam (logId/logDateTime/
// handleCode/handleMsg), NOT the LogResult shape used by the /log endpoint.
func (e *Executor) callback(ctx context.Context, logID, logDateTime int64, res handlerResult) error {
	return e.postAdmin(ctx, "/api/callback", []HandleCallbackParam{{
		LogID:       logID,
		LogDateTime: logDateTime,
		HandleCode:  res.code,
		HandleMsg:   res.msg,
	}})
}

// postAdmin POSTs body as JSON to path on every admin address. A transport
// failure or a non-2xx response is an error; every admin is still attempted,
// and all failures are returned together.
func (e *Executor) postAdmin(ctx context.Context, path string, body any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return errutil.Explain(err, "xxljob: encode %s request failed", path)
	}
	var errs []error
	for _, base := range e.cfg.AdminAddresses {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(payload))
		if err != nil {
			errs = append(errs, errutil.Explain(err, "xxljob: build %s request for %s failed", path, base))
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		if e.cfg.AccessToken != "" {
			req.Header.Set("XXL-JOB-ACCESS-TOKEN", e.cfg.AccessToken)
		}
		resp, err := e.admin.Do(req)
		if err != nil {
			errs = append(errs, errutil.Explain(err, "xxljob: POST %s%s failed", base, path))
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			errs = append(errs, errutil.Explain(nil, "xxljob: POST %s%s returned %s", base, path, resp.Status))
		}
	}
	return errors.Join(errs...)
}

// Health returns an indicator that reports whether the callback server is
// serving (the executor is ready). Named after the instance name, matching
// the bean name in starter.go (sibling-starters convention).
func (e *Executor) Health() *health.Indicator {
	return &health.Indicator{Name: "xxljob:" + e.instanceName, Probe: func(ctx context.Context) error {
		if !e.listening.Load() {
			return errutil.Explain(nil, "xxljob: callback server is not listening")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			"http://127.0.0.1:"+strconv.Itoa(e.cfg.Port)+"/beat", nil)
		if err != nil {
			return errutil.Explain(err, "xxljob: build callback probe failed")
		}
		resp, err := e.admin.Do(req)
		if err != nil {
			return errutil.Explain(err, "xxljob: callback server is not reachable")
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return errutil.Explain(nil, "xxljob: callback server /beat returned %s", resp.Status)
		}
		return nil
	}}
}

func writeTriggerResponse(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(TriggerResponse{Code: code, Msg: msg})
}
