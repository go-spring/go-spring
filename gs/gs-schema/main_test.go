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
	"encoding/json"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCheckNames(t *testing.T) {
	cases := []struct {
		name string
		decl componentDecl
		want string
	}{
		{
			name: "capability root",
			decl: componentDecl{name: "lock-redis", kind: "lock", claims: []componentClaim{
				{prefix: "spring.lock", backend: "redis"},
			}},
		},
		{
			name: "concrete descendant",
			decl: componentDecl{name: "widget-store", kind: "widget", claims: []componentClaim{
				{prefix: "spring.widget.store"},
			}},
		},
		{
			name: "capability descendant",
			decl: componentDecl{name: "kafka", kind: "messaging", claims: []componentClaim{
				{prefix: "spring.messaging.publisher", backend: "kafka"},
				{prefix: "spring.messaging.consumer", backend: "kafka"},
			}},
		},
		{
			name: "missing kind",
			decl: componentDecl{name: "x", claims: []componentClaim{
				{prefix: "spring.lock", backend: "redis"},
			}},
			want: "starter.Kind is required",
		},
		{
			name: "non-framework prefix",
			decl: componentDecl{name: "x", kind: "lock", claims: []componentClaim{
				{prefix: "app.lock", backend: "redis"},
			}},
			want: "not a framework root under spring.",
		},
		{
			name: "outside the family",
			decl: componentDecl{name: "x", kind: "lock", claims: []componentClaim{
				{prefix: "spring.cache", backend: "redis"},
			}},
			want: "is not under spring.lock",
		},
		{
			name: "partial segment is not a descendant",
			decl: componentDecl{name: "x", kind: "lock", claims: []componentClaim{
				{prefix: "spring.lock-exp", backend: "redis"},
			}},
			want: "is not under spring.lock",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkNames(&c.decl)
			if c.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error containing %q, got %v", c.want, err)
			}
		})
	}
}

func TestParseConfigTable(t *testing.T) {
	md := `# Doc

| Key | Type | Default | Behavior |
|-----|------|---------|----------|
| ` + "`ttl`" + ` | duration | ` + "`30s`" + ` | x |
| ` + "`read-timeout` / `write-timeout`" + ` | duration | 0 | y |

| Symptom | Cause |
|---------|-------|
| ` + "`Unlock`" + ` | z |
`
	rows := parseConfigTable(md)
	if len(rows) != 2 {
		t.Fatalf("want 2 rows, got %d", len(rows))
	}
	if !reflect.DeepEqual(rows[0].keys, []string{"ttl"}) {
		t.Fatalf("row 0 keys = %v", rows[0].keys)
	}
	if !reflect.DeepEqual(rows[1].keys, []string{"read-timeout", "write-timeout"}) {
		t.Fatalf("row 1 keys = %v", rows[1].keys)
	}
}

func TestCheckDocs(t *testing.T) {
	root := &Node{Type: "object", Properties: map[string]*Node{
		"ttl":        {Type: "string", Duration: true, Default: "30s", HasDefault: true},
		"client":     {Type: "string"},
		"parse-time": {Type: "boolean", Default: false, HasDefault: true},
		"tls":        {Type: "object"},
	}}
	cases := []struct {
		name    string
		rows    string
		wantErr bool
	}{
		{
			name: "matching table, missing keys are warnings",
			rows: "| `ttl` | duration | `30s` |\n| `client` | string | — |\n| `parse-time` | bool | **false** |\n",
		},
		{
			name:    "type mismatch",
			rows:    "| `ttl` | string | `30s` |\n",
			wantErr: true,
		},
		{
			name:    "default mismatch",
			rows:    "| `ttl` | duration | `10s` |\n",
			wantErr: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			md := "| Key | Type | Default | Behavior |\n|---|---|---|---|\n" + c.rows
			path := filepath.Join(t.TempDir(), "USAGE.md")
			if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
				t.Fatal(err)
			}
			err := checkDocs(path, root)
			if c.wantErr && err == nil {
				t.Fatalf("want error, got nil")
			}
			if !c.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestCheckComponent(t *testing.T) {
	cfg := types.Typ[types.Int]
	happy := componentDecl{
		name: "lock-redis", kind: "lock",
		claims:  []componentClaim{{prefix: "spring.lock", backend: "redis"}},
		configs: []types.Type{cfg},
	}
	cases := []struct {
		name     string
		decl     componentDecl
		bindings []binding
		want     string
	}{
		{
			name:     "happy path",
			decl:     happy,
			bindings: []binding{{prefix: "spring.lock", mode: "entries", impl: "redis", typ: cfg}},
		},
		{
			name:     "empty name",
			decl:     componentDecl{kind: "lock"},
			bindings: []binding{{prefix: "spring.lock", mode: "entries", impl: "redis", typ: cfg}},
			want:     "component name is empty",
		},
		{
			name:     "binding not claimed",
			decl:     happy,
			bindings: []binding{{prefix: "spring.lock", mode: "entries", impl: "etcd", typ: cfg}},
			want:     "is not declared by starter.Claims",
		},
		{
			name:     "config type not declared",
			decl:     happy,
			bindings: []binding{{prefix: "spring.lock", mode: "entries", impl: "redis", typ: types.Typ[types.String]}},
			want:     "is not declared by starter.Config",
		},
		{
			name: "claim without binding",
			decl: componentDecl{
				name: "lock-redis", kind: "lock",
				claims: []componentClaim{
					{prefix: "spring.lock", backend: "redis"},
					{prefix: "spring.lock.extra", backend: "redis"},
				},
				configs: []types.Type{cfg},
			},
			bindings: []binding{{prefix: "spring.lock", mode: "entries", impl: "redis", typ: cfg}},
			want:     "has no matching binding",
		},
		{
			name: "schema with bindings",
			decl: componentDecl{
				name: "config-file", kind: "config", hasSchema: true,
				schema: &Node{Type: "object"},
			},
			bindings: []binding{{prefix: "spring.lock", mode: "entries", impl: "redis", typ: cfg}},
			want:     "declares ConfigSchema and config bindings",
		},
		{
			name: "schema with claims",
			decl: componentDecl{
				name: "config-file", kind: "config", hasSchema: true,
				schema: &Node{Type: "object"},
				claims: []componentClaim{{prefix: "spring.config"}},
			},
			want: "declares ConfigSchema together with Claims/Config",
		},
		{
			name: "unreadable schema",
			decl: componentDecl{
				name: "config-file", kind: "config", hasSchema: true,
			},
			want: "literal is not statically readable",
		},
		{
			name: "declares nothing",
			decl: componentDecl{name: "empty", kind: "empty"},
			want: "declares no config binding and no ConfigSchema",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkComponent(&c.decl, c.bindings)
			if c.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error containing %q, got %v", c.want, err)
			}
		})
	}
}

// TestApplyClaimBackends pins the join used by a capability component that
// binds one struct at its prefix: conf.Bind cannot carry the discriminator, so
// the declaration supplies it and the Claims cross-check still applies.
func TestApplyClaimBackends(t *testing.T) {
	comp := &componentDecl{claims: []componentClaim{
		{prefix: "spring.governance.source", backend: "etcd"},
	}}
	got := applyClaimBackends(comp, []binding{
		{prefix: "spring.governance.source", mode: "root"},
		{prefix: "spring.lock", mode: "entries", impl: "redis"},
	})
	if got[0].impl != "etcd" {
		t.Fatalf("root binding impl = %q, want the claim's backend", got[0].impl)
	}
	if got[1].impl != "redis" {
		t.Fatalf("entries binding impl = %q, want it preserved", got[1].impl)
	}
}

// TestApplyExprMinItems pins the off-by-one: len($) > N requires at least N+1
// items, and a missing slice binds empty (so the field is required).
func TestApplyExprMinItems(t *testing.T) {
	n := &Node{}
	applyExpr(n, "len($) > 0")
	if n.MinItems == nil || *n.MinItems != 1 {
		t.Fatalf("minItems = %v, want 1", n.MinItems)
	}
}

func TestStructNodeMinItemsRequired(t *testing.T) {
	st := types.NewStruct(
		[]*types.Var{types.NewField(0, nil, "Endpoints", types.NewSlice(types.Typ[types.String]), false)},
		[]string{`value:"${endpoints}" expr:"len($) > 0"`},
	)
	n := structNode(st, nil)
	ep, ok := n.Properties["endpoints"]
	if !ok || ep.Type != "array" {
		t.Fatalf("endpoints property = %+v", ep)
	}
	if ep.MinItems == nil || *ep.MinItems != 1 {
		t.Fatalf("endpoints minItems = %v, want 1", ep.MinItems)
	}
	for _, k := range n.Required {
		if k == "endpoints" {
			return
		}
	}
	t.Fatalf("endpoints is missing from required %v", n.Required)
}

func TestStructNodeEnum(t *testing.T) {
	st := types.NewStruct(
		[]*types.Var{types.NewField(0, nil, "Model", types.Typ[types.String], false)},
		[]string{`value:"${model:=table}" expr:"$ == 'table' || $ == 'tree'"`},
	)
	n := structNode(st, nil)
	model, ok := n.Properties["model"]
	if !ok || model.Type != "string" {
		t.Fatalf("model property = %+v", model)
	}
	if got := strings.Join(model.Enum, ","); got != "table,tree" {
		t.Fatalf("model enum = %q, want table,tree", got)
	}
	if model.Const != "" {
		t.Fatalf("model const = %q, want empty", model.Const)
	}
	if !model.HasDefault || model.Default != "table" {
		t.Fatalf("model default = %v/%v, want table/true", model.Default, model.HasDefault)
	}
	for _, k := range n.Required {
		if k == "model" {
			t.Fatalf("defaulted enum model is unexpectedly required: %v", n.Required)
		}
	}
}

func TestStructNodeConst(t *testing.T) {
	st := types.NewStruct(
		[]*types.Var{types.NewField(0, nil, "Backend", types.Typ[types.String], false)},
		[]string{`value:"${backend}" expr:"$ == 'redis'"`},
	)
	n := structNode(st, nil)
	backend, ok := n.Properties["backend"]
	if !ok {
		t.Fatalf("backend property missing")
	}
	if backend.Const != "redis" || len(backend.Enum) != 0 {
		t.Fatalf("backend const=%q enum=%v, want redis and no enum", backend.Const, backend.Enum)
	}
	for _, k := range n.Required {
		if k == "backend" {
			return
		}
	}
	t.Fatalf("backend is missing from required %v", n.Required)
}

func TestNodeEnumJSON(t *testing.T) {
	in := &Node{Type: "string", Enum: []string{"table", "tree"}}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("Marshal returned error: %v", err)
	}
	if !strings.Contains(string(raw), `"enum":["table","tree"]`) {
		t.Fatalf("marshaled node %s does not carry the enum", raw)
	}
	var out Node
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("Unmarshal returned error: %v", err)
	}
	if !reflect.DeepEqual(out.Enum, in.Enum) {
		t.Fatalf("round-tripped enum = %v, want %v", out.Enum, in.Enum)
	}
}

// TestStripPrefixDefault pins that a tag's default — "${spring.kafka:=}" makes
// an absent table legal — is not part of the claim prefix.
func TestStripPrefixDefault(t *testing.T) {
	for in, want := range map[string]string{
		"${spring.dubbo.server:=}": "spring.dubbo.server",
		"${spring.kafka}":          "spring.kafka",
		"spring.lock":              "spring.lock",
		"${spring.servers:=x}":     "spring.servers",
	} {
		if got := stripPrefix(in); got != want {
			t.Fatalf("stripPrefix(%q) = %q, want %q", in, got, want)
		}
	}
}
