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

// Package luafilter runs a Lua script as an HTTP middleware: a request filter
// at the net/http layer, the position an Envoy or OpenResty Lua filter occupies
// in a gateway data plane, so it is agnostic to whichever web framework sits
// behind it.
//
// It is a plain library. It registers no bean and reads no configuration: the
// caller names the script, wraps the handler it wants protected, and closes the
// filter when done. To use one as a gateway route filter, export it as a
// gateway.FilterWrapper bean and name that bean in the route:
//
//	gs.Provide(newGuard).
//		As[gateway.FilterWrapper]().
//		Name("guard").
//		Destroy((*luafilter.Filter).Close)
//
// and refer to it with filters=lua(guard).
//
// The script is compiled once by [New]; each request borrows a sandboxed VM
// from a pool and runs it. The host API the script sees:
//
//	req.method, req.path            the request line
//	req.header(name), req.query(k)  request headers and query parameters
//	resp.set_header(k, v)           set a response header
//	deny([status], [message])       write the response and short-circuit
//	log(msg)                        one line through the go-spring log pipeline
package luafilter

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	lua "github.com/yuin/gopher-lua"
	"github.com/yuin/gopher-lua/parse"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

var tag = log.RegisterAppTag("lua_filter", "")

// Filter is a Lua-script-backed HTTP middleware. Build one with [New].
type Filter struct {
	script string
	proto  atomic.Pointer[lua.FunctionProto] // swapped atomically by Reload
	pool   sync.Pool

	mu     sync.Mutex    // guards states
	states []*lua.LState // every VM the pool has created, closed by Close
}

// New compiles the Lua script at script into a reusable function prototype
// and prepares a pool of sandboxed VMs. It fails when the file cannot be read
// or does not compile.
func New(ctx context.Context, script string) (*Filter, error) {
	proto, err := compileFile(script)
	if err != nil {
		return nil, err
	}
	log.Info(ctx, tag, "create lua filter success", log.String("script", script))
	f := &Filter{script: script}
	f.proto.Store(proto)
	f.pool.New = func() any {
		L := newSandbox()
		f.mu.Lock()
		f.states = append(f.states, L)
		f.mu.Unlock()
		return L
	}
	return f, nil
}

// Wrap returns an http.Handler that runs the Lua script before delegating to
// next. It is the seam a gateway route's lua(<bean>) filter calls.
func (f *Filter) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		L := f.pool.Get().(*lua.LState)
		defer func() {
			L.SetTop(0)
			f.pool.Put(L)
		}()

		st := &reqState{r: r, w: w}
		f.install(L, st)

		L.Push(L.NewFunctionFromProto(f.proto.Load()))
		if err := L.PCall(0, 0, nil); err != nil {
			http.Error(w, "lua filter error: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if st.denied {
			return // deny() already wrote the response
		}
		next.ServeHTTP(w, r)
	})
}

// Reload recompiles the script from disk and atomically swaps it in. In-flight
// requests finish against the previous prototype; subsequent requests pick up
// the new one. It returns an error (leaving the running script untouched) if the
// new source fails to compile, so a bad edit can never take the filter down.
func (f *Filter) Reload() error {
	proto, err := compileFile(f.script)
	if err != nil {
		return err
	}
	f.proto.Store(proto)
	return nil
}

// Close releases every VM the pool has created. The caller must have stopped
// sending requests to the filter first: a request in flight holds one of those
// VMs.
func (f *Filter) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, L := range f.states {
		L.Close()
	}
	f.states = nil
}

// reqState carries the per-request bridge between Go and the Lua VM.
type reqState struct {
	r      *http.Request
	w      http.ResponseWriter
	denied bool
}

// install registers the host API as globals bound to this request's state.
// Re-binding per request keeps the pooled VM stateless between calls.
func (f *Filter) install(L *lua.LState, st *reqState) {
	req := L.NewTable()
	L.SetField(req, "method", lua.LString(st.r.Method))
	L.SetField(req, "path", lua.LString(st.r.URL.Path))
	L.SetField(req, "header", L.NewFunction(func(l *lua.LState) int {
		l.Push(lua.LString(st.r.Header.Get(l.CheckString(1))))
		return 1
	}))
	L.SetField(req, "query", L.NewFunction(func(l *lua.LState) int {
		l.Push(lua.LString(st.r.URL.Query().Get(l.CheckString(1))))
		return 1
	}))
	L.SetGlobal("req", req)

	resp := L.NewTable()
	L.SetField(resp, "set_header", L.NewFunction(func(l *lua.LState) int {
		st.w.Header().Set(l.CheckString(1), l.CheckString(2))
		return 0
	}))
	L.SetGlobal("resp", resp)

	// deny(status, message) short-circuits the chain. Scripts should return
	// immediately after calling it.
	L.SetGlobal("deny", L.NewFunction(func(l *lua.LState) int {
		status := l.OptInt(1, http.StatusForbidden)
		msg := l.OptString(2, "denied by lua filter")
		st.denied = true
		st.w.WriteHeader(status)
		_, _ = st.w.Write([]byte(msg))
		return 0
	}))

	// log(msg) bridges script logging into the go-spring log pipeline.
	L.SetGlobal("log", L.NewFunction(func(l *lua.LState) int {
		log.Info(st.r.Context(), tag, "[", log.String("script", f.script), log.String("msg", l.CheckString(1)))
		return 0
	}))
}

// compileFile reads and compiles a Lua source file into a reusable function
// prototype.
func compileFile(path string) (*lua.FunctionProto, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, errutil.Explain(err, "lua filter: read script %s", path)
	}
	chunk, err := parse.Parse(strings.NewReader(string(src)), path)
	if err != nil {
		return nil, errutil.Explain(err, "lua filter: compile script %s", path)
	}
	proto, err := lua.Compile(chunk, path)
	if err != nil {
		return nil, errutil.Explain(err, "lua filter: compile script %s", path)
	}
	return proto, nil
}

// newSandbox builds a restricted Lua VM: only pure-computation libraries are
// opened, and the filesystem/loader escapes that OpenBase would otherwise
// expose are stripped. The request-facing capabilities are limited to the host
// API injected per request in install.
func newSandbox() *lua.LState {
	L := lua.NewState(lua.Options{SkipOpenLibs: true})
	for _, lib := range []struct {
		name string
		open lua.LGFunction
	}{
		{lua.BaseLibName, lua.OpenBase},
		{lua.TabLibName, lua.OpenTable},
		{lua.StringLibName, lua.OpenString},
		{lua.MathLibName, lua.OpenMath},
	} {
		L.Push(L.NewFunction(lib.open))
		L.Push(lua.LString(lib.name))
		L.Call(1, 0)
	}
	for _, g := range []string{"dofile", "loadfile", "load", "loadstring", "collectgarbage"} {
		L.SetGlobal(g, lua.LNil)
	}
	return L
}
