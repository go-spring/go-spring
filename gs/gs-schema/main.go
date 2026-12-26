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

// gs-schema derives a starter's JSON schema from its own declarations and
// diffs it against the hand-written schema.json.
//
// It reads two declarations:
//
//   - the config roots from the starter's own bindings —
//     conf.BindByBackend[T](p, "${prefix}", impl) and
//     conf.BindEach(p, "${prefix}", func(name string, c Config) error) — so the
//     same declaration that wires the starter also declares what it configures;
//   - a starter.Component(...) component declaration, when present, is
//     cross-checked against those bindings (name, claims, config types must
//     agree) and supplies the schema of a mechanism starter that binds no
//     struct through starter.ConfigSchema.
//
// This is a feasibility tool (the first step of the T1 "self-describing
// component" work), not yet a production generator: cross-field Validate()
// rules and free-form prose cannot be derived, and an existing top-level
// description is preserved on write.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

const schemaURL = "https://json-schema.org/draft/2020-12/schema"

var (
	dirFlag     = flag.String("dir", ".", "starter directory to derive the schema from")
	schemaFlag  = flag.String("schema", "", "schema.json path (default <dir>/schema.json)")
	writeFlag   = flag.Bool("write", false, "write the generated schema back to the schema path")
	checkFlag   = flag.Bool("check", false, "exit non-zero when the generated schema conflicts with the hand-written one")
	jsonFlag    = flag.Bool("json", false, "print the generated schema as JSON instead of the diff report")
	docsFlag    = flag.String("docs", "", "USAGE.md path; check its config table against the derived schema")
	catalogFlag = flag.String("catalog", "", "root directory; write a static component catalog for every starter under it")
)

// Node is one JSON-schema node. The custom (un)marshaler keeps "no default"
// distinguishable from an explicit empty/zero default.
type Node struct {
	SchemaURL   string           `json:"-"`
	Type        string           `json:"-"`
	Title       string           `json:"-"`
	Description string           `json:"-"`
	Const       string           `json:"-"`
	Enum        []string         `json:"-"`
	Default     any              `json:"-"`
	HasDefault  bool             `json:"-"`
	Properties  map[string]*Node `json:"-"`
	Items       *Node            `json:"-"`
	Required    []string         `json:"-"`
	Additional  any              `json:"-"` // *Node or false

	// Constraints derived from expr tags; nil when absent.
	Minimum          *float64 `json:"-"`
	ExclusiveMinimum *float64 `json:"-"`
	Maximum          *float64 `json:"-"`
	ExclusiveMaximum *float64 `json:"-"`
	MinItems         *int     `json:"-"`
	MinLength        *int     `json:"-"`

	// Duration marks a Go time.Duration formatted as a string, so an empty
	// default ("" vs "0") compares as equivalent.
	Duration bool `json:"-"`
}

func (n *Node) MarshalJSON() ([]byte, error) {
	m := map[string]any{"type": n.Type}
	if n.SchemaURL != "" {
		m["$schema"] = n.SchemaURL
	}
	if n.Title != "" {
		m["title"] = n.Title
	}
	if n.Description != "" {
		m["description"] = n.Description
	}
	if n.Const != "" {
		m["const"] = n.Const
	}
	if len(n.Enum) > 0 {
		m["enum"] = n.Enum
	}
	if n.HasDefault {
		m["default"] = n.Default
	}
	if len(n.Properties) > 0 {
		m["properties"] = n.Properties
	}
	if len(n.Required) > 0 {
		m["required"] = n.Required
	}
	if n.Items != nil {
		m["items"] = n.Items
	}
	if n.Additional != nil {
		m["additionalProperties"] = n.Additional
	}
	if n.Minimum != nil {
		m["minimum"] = *n.Minimum
	}
	if n.ExclusiveMinimum != nil {
		m["exclusiveMinimum"] = *n.ExclusiveMinimum
	}
	if n.Maximum != nil {
		m["maximum"] = *n.Maximum
	}
	if n.ExclusiveMaximum != nil {
		m["exclusiveMaximum"] = *n.ExclusiveMaximum
	}
	if n.MinItems != nil {
		m["minItems"] = *n.MinItems
	}
	if n.MinLength != nil {
		m["minLength"] = *n.MinLength
	}
	return json.Marshal(m)
}

func (n *Node) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	for key, dst := range map[string]any{
		"$schema": &n.SchemaURL, "type": &n.Type, "title": &n.Title, "description": &n.Description,
		"const": &n.Const, "enum": &n.Enum, "properties": &n.Properties, "required": &n.Required,
	} {
		if v, ok := raw[key]; ok {
			if err := json.Unmarshal(v, dst); err != nil {
				return err
			}
		}
	}
	if v, ok := raw["default"]; ok {
		n.HasDefault = true
		if err := json.Unmarshal(v, &n.Default); err != nil {
			return err
		}
	}
	if v, ok := raw["items"]; ok {
		var child Node
		if err := json.Unmarshal(v, &child); err != nil {
			return err
		}
		n.Items = &child
	}
	if v, ok := raw["minimum"]; ok {
		var f float64
		if err := json.Unmarshal(v, &f); err != nil {
			return err
		}
		n.Minimum = &f
	}
	if v, ok := raw["exclusiveMinimum"]; ok {
		var f float64
		if err := json.Unmarshal(v, &f); err == nil {
			n.ExclusiveMinimum = &f
		}
	}
	if v, ok := raw["maximum"]; ok {
		var f float64
		if err := json.Unmarshal(v, &f); err != nil {
			return err
		}
		n.Maximum = &f
	}
	if v, ok := raw["exclusiveMaximum"]; ok {
		var f float64
		if err := json.Unmarshal(v, &f); err == nil {
			n.ExclusiveMaximum = &f
		}
	}
	if v, ok := raw["minItems"]; ok {
		var i int
		if err := json.Unmarshal(v, &i); err != nil {
			return err
		}
		n.MinItems = &i
	}
	if v, ok := raw["minLength"]; ok {
		var i int
		if err := json.Unmarshal(v, &i); err != nil {
			return err
		}
		n.MinLength = &i
	}
	if v, ok := raw["additionalProperties"]; ok {
		if string(v) == "false" {
			n.Additional = false
		} else {
			var child Node
			if err := json.Unmarshal(v, &child); err != nil {
				return err
			}
			n.Additional = &child
		}
	}
	return nil
}

type binding struct {
	prefix string
	mode   string // "entries" (BindByBackend) or "root" (BindEach)
	typ    types.Type
	impl   string
}

var (
	constExpr    = regexp.MustCompile(`==\s*'([^']+)'`)
	notEmptyExpr = regexp.MustCompile(`\$ != ''`)
	geExpr       = regexp.MustCompile(`^(?:int\(\$\)|\$)\s*>=\s*([0-9.]+)`)
	gtExpr       = regexp.MustCompile(`^(?:int\(\$\)|\$)\s*>\s*([0-9.]+)`)
	leExpr       = regexp.MustCompile(`^(?:int\(\$\)|\$)\s*<=\s*([0-9.]+)`)
	ltExpr       = regexp.MustCompile(`^(?:int\(\$\)|\$)\s*<\s*([0-9.]+)`)
	minItemsExpr = regexp.MustCompile(`len\(\$\)\s*>\s*([0-9]+)`)
)

func norm(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", " ")), " ")
}

func isDuration(t types.Type) bool {
	named, ok := t.(*types.Named)
	if !ok {
		return false
	}
	obj := named.Obj()
	return obj.Pkg() != nil && obj.Pkg().Path() == "time" && obj.Name() == "Duration"
}

func unquote(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind.String() != "STRING" {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

func stripPrefix(p string) string {
	// A tag may carry a default — "${spring.kafka:=}" makes an absent table
	// legal — and the claim is still the bare prefix, so drop the default.
	key, _, _ := parseTag(p)
	return key
}

func main() {
	verbosity, rest := stripVerbosity(os.Args[1:])
	os.Args = append([]string{os.Args[0]}, rest...)
	flag.Parse()
	if verbosity >= 1 {
		fmt.Printf("[INFO] argv: %s\n", strings.Join(os.Args, " "))
	}
	if verbosity >= 2 {
		if cwd, err := os.Getwd(); err == nil {
			fmt.Printf("[INFO] cwd: %s\n", cwd)
		}
	}
	if *catalogFlag != "" {
		if err := writeCatalog(*catalogFlag, os.Stdout); err != nil {
			fail(err)
		}
		return
	}

	dir, err := filepath.Abs(*dirFlag)
	if err != nil {
		fail(err)
	}
	schemaPath := *schemaFlag
	if schemaPath == "" {
		schemaPath = filepath.Join(dir, "schema.json")
	}
	fmt.Printf("[INFO] schema dir=%s\n", dir)

	pkg, docs, err := loadPackage(dir)
	if err != nil {
		fail(err)
	}

	bindings := findBindings(pkg)
	comp := findComponent(pkg)
	var gen *Node
	switch {
	case comp != nil:
		bindings = applyClaimBackends(comp, bindings)
		if err := checkComponent(comp, bindings); err != nil {
			fail(err)
		}
		if comp.hasSchema {
			gen = comp.schema
		} else {
			gen = buildSchema(bindings, docs)
		}
	case len(bindings) == 0:
		fail(fmt.Errorf("no conf.BindByBackend / conf.BindEach call and no starter.Component component found in %s", dir))
	default:
		gen = buildSchema(bindings, docs)
	}

	if *docsFlag != "" {
		if err := checkDocs(*docsFlag, gen); err != nil {
			fail(err)
		}
		return
	}

	if *jsonFlag {
		out, err := json.MarshalIndent(gen, "", "  ")
		if err != nil {
			fail(err)
		}
		fmt.Println(string(out))
		return
	}

	hand := readSchema(schemaPath)
	// Object-level prose (root, named roots, shared blocks) stays hand-written;
	// leaf descriptions come from the field doc comments. Merge before both diff
	// and write so the two modes agree.
	mergeDescriptions(gen, hand)
	if *writeFlag {
		out, err := json.MarshalIndent(gen, "", "  ")
		if err != nil {
			fail(err)
		}
		out = append(out, '\n')
		if err := os.WriteFile(schemaPath, out, 0o644); err != nil {
			fail(err)
		}
		fmt.Printf("wrote %s\n", schemaPath)
		return
	}
	diff(schemaPath, gen, hand)
}

// loadPackage loads and type-checks one starter directory, returning the
// package plus the doc comments of every field it can see (including imported
// packages), which structNode uses for descriptions.
func loadPackage(dir string) (*packages.Package, map[types.Object]string, error) {
	cfg := &packages.Config{Dir: dir, Mode: packages.LoadAllSyntax}
	pkgs, err := packages.Load(cfg, ".")
	if err != nil {
		return nil, nil, err
	}
	if len(pkgs) == 0 {
		return nil, nil, fmt.Errorf("%s: no Go package loaded", dir)
	}
	for _, p := range pkgs {
		if len(p.Errors) > 0 {
			return nil, nil, fmt.Errorf("%s: %s", dir, p.Errors[0].Error())
		}
	}
	return pkgs[0], collectDocs(pkgs), nil
}

func collectDocs(pkgs []*packages.Package) map[types.Object]string {
	docs := map[types.Object]string{}
	seen := map[*packages.Package]bool{}
	var walk func(*packages.Package)
	walk = func(p *packages.Package) {
		if p == nil || seen[p] {
			return
		}
		seen[p] = true
		if p.TypesInfo != nil {
			for _, file := range p.Syntax {
				ast.Inspect(file, func(n ast.Node) bool {
					f, ok := n.(*ast.Field)
					if !ok || len(f.Names) == 0 {
						return true
					}
					var text string
					if f.Doc != nil {
						text += f.Doc.Text()
					}
					if f.Comment != nil {
						text += f.Comment.Text()
					}
					text = norm(text)
					if text == "" {
						return true
					}
					for _, name := range f.Names {
						if obj := p.TypesInfo.Defs[name]; obj != nil {
							docs[obj] = text
						}
					}
					return true
				})
			}
		}
		for _, imp := range p.Imports {
			walk(imp)
		}
	}
	for _, p := range pkgs {
		walk(p)
	}
	return docs
}

// catalogItem is one starter's entry in the static component catalog. For a
// starter that has adopted starter.Component the identity comes from the
// declaration; otherwise the name is the directory and the claims/config types
// are derived from the bindings, so the catalog still covers the whole repo.
type catalogItem struct {
	Dir      string   `json:"dir"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind,omitempty"`
	Declared bool     `json:"declared"`
	Claims   []string `json:"claims,omitempty"`
	Configs  []string `json:"configs,omitempty"`
	Schema   string   `json:"schema"`
}

// writeCatalog walks root, and for every directory containing a schema.json
// emits one catalog entry. The output is the static counterpart of the
// actuator's /components: a build-time index of what each starter owns, meant
// for the DesignPlan "component selection" step.
func writeCatalog(root string, w io.Writer) error {
	var items []catalogItem
	var skipped []skippedItem
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if d.Name() == "example" {
			return filepath.SkipDir
		}
		if _, err := os.Stat(filepath.Join(p, "schema.json")); err != nil {
			return nil
		}
		item, err := catalogItemFor(p)
		if err != nil {
			// A broken dependency must not hide the rest of the catalog. The
			// entry is recorded in "skipped" so the gap is visible in the
			// artifact, not only on stderr.
			skipped = append(skipped, skippedItem{Dir: filepath.ToSlash(p), Error: err.Error()})
			fmt.Fprintf(os.Stderr, "gs-schema: catalog skipped %s: %v\n", p, err)
			return nil
		}
		items = append(items, item)
		return nil
	})
	if err != nil {
		return err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Dir < items[j].Dir })
	sort.Slice(skipped, func(i, j int) bool { return skipped[i].Dir < skipped[j].Dir })
	out := map[string]any{"components": items}
	if len(skipped) > 0 {
		out["skipped"] = skipped
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

type skippedItem struct {
	Dir   string `json:"dir"`
	Error string `json:"error"`
}

func catalogItemFor(dir string) (catalogItem, error) {
	pkg, _, err := loadPackage(dir)
	if err != nil {
		return catalogItem{}, err
	}
	item := catalogItem{
		Dir:    filepath.ToSlash(dir),
		Name:   path.Base(filepath.ToSlash(dir)),
		Schema: filepath.ToSlash(filepath.Join(dir, "schema.json")),
	}
	if comp := findComponent(pkg); comp != nil {
		item.Declared = true
		item.Name = comp.name
		item.Kind = comp.kind
		for _, c := range comp.claims {
			item.Claims = append(item.Claims, claimString(c))
		}
		for _, t := range comp.configs {
			item.Configs = append(item.Configs, types.TypeString(t, nil))
		}
	} else {
		for _, b := range findBindings(pkg) {
			item.Claims = append(item.Claims, claimString(componentClaim{prefix: b.prefix, backend: b.impl}))
			item.Configs = append(item.Configs, types.TypeString(b.typ, nil))
		}
	}
	item.Claims = dedup(item.Claims)
	item.Configs = dedup(item.Configs)
	return item, nil
}

func claimString(c componentClaim) string {
	if c.backend != "" {
		return c.prefix + " (backend=" + c.backend + ")"
	}
	return c.prefix
}

func findBindings(p *packages.Package) []binding {
	var out []binding
	for _, file := range p.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch fun := call.Fun.(type) {
			case *ast.IndexExpr:
				// conf.BindByBackend[T](p, "${prefix}", impl)
				sel, ok := fun.X.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "BindByBackend" || len(call.Args) < 3 {
					return true
				}
				prefix, ok1 := unquote(call.Args[1])
				impl, ok2 := unquote(call.Args[2])
				t := p.TypesInfo.TypeOf(fun.Index)
				if ok1 && ok2 && t != nil {
					out = append(out, binding{prefix: stripPrefix(prefix), mode: "entries", typ: t, impl: impl})
				}
			case *ast.SelectorExpr:
				switch fun.Sel.Name {
				case "BindEach":
					// conf.BindEach(p, "${prefix}", func(name string, c Config) error {...})
					if len(call.Args) < 3 {
						return true
					}
					prefix, ok := unquote(call.Args[1])
					lit, ok2 := call.Args[2].(*ast.FuncLit)
					if !ok || !ok2 {
						return true
					}
					ft, ok3 := p.TypesInfo.TypeOf(lit).Underlying().(*types.Signature)
					if !ok3 || ft.Params().Len() < 2 {
						return true
					}
					out = append(out, binding{prefix: stripPrefix(prefix), mode: "root", typ: ft.Params().At(1).Type()})
				case "Bind":
					// conf.Bind(p, "${prefix}", &Config{}) or conf.Bind(p, &cfg, "${prefix}")
					if len(call.Args) < 3 {
						return true
					}
					if prefix, ok := unquote(call.Args[1]); ok {
						out = appendBindingExpr(out, p, stripPrefix(prefix), "root", call.Args[2])
					} else if prefix, ok := unquote(call.Args[2]); ok {
						out = appendBindingExpr(out, p, stripPrefix(prefix), "root", call.Args[1])
					}
				case "Provide":
					// gs.Provide(newServer, gs.IndexArg(2, gs.TagArg("${spring.gin.server}")))
					out = appendProvideBindings(out, p, call)
				}
			}
			return true
		})
	}
	return dedupBindings(out)
}

// appendProvideBindings reads the config tag arguments of one Provide call and
// maps each to the constructor parameter it binds.
func appendProvideBindings(out []binding, p *packages.Package, call *ast.CallExpr) []binding {
	if len(call.Args) < 2 {
		return out
	}
	ft, ok := p.TypesInfo.TypeOf(call.Args[0]).Underlying().(*types.Signature)
	if !ok {
		return out
	}
	pos := 0
	for _, arg := range call.Args[1:] {
		ic, ok := arg.(*ast.CallExpr)
		if !ok || len(ic.Args) == 0 {
			pos++
			continue
		}
		sel, ok := ic.Fun.(*ast.SelectorExpr)
		if !ok {
			pos++
			continue
		}
		switch sel.Sel.Name {
		case "IndexArg":
			idx, ok := intLit(ic.Args[0])
			if !ok {
				continue
			}
			pos = idx + 1
			if len(ic.Args) > 1 {
				if prefix, ok := tagPrefix(ic.Args[1]); ok {
					out = appendParam(out, ft, prefix, idx)
				}
			}
		case "TagArg":
			if prefix, ok := literalPrefix(ic.Args[0]); ok {
				out = appendParam(out, ft, prefix, pos)
			}
			pos++
		default:
			pos++
		}
	}
	return out
}

func appendParam(out []binding, ft *types.Signature, prefix string, idx int) []binding {
	if idx < 0 || idx >= ft.Params().Len() {
		return out
	}
	t := ft.Params().At(idx).Type()
	if _, ok := t.Underlying().(*types.Struct); !ok {
		return out
	}
	return append(out, binding{prefix: prefix, mode: "root", typ: t})
}

// appendBindingExpr records a config bound directly to an expression type,
// e.g. &Config{} in conf.Bind.
func appendBindingExpr(out []binding, p *packages.Package, prefix, mode string, expr ast.Expr) []binding {
	t := p.TypesInfo.TypeOf(expr)
	if t == nil {
		return out
	}
	if ptr, ok := t.Underlying().(*types.Pointer); ok {
		t = ptr.Elem()
	}
	if _, ok := t.Underlying().(*types.Struct); !ok {
		return out
	}
	return append(out, binding{prefix: prefix, mode: mode, typ: t})
}

// tagPrefix returns the config prefix of a gs.TagArg("${prefix}") expression.
func tagPrefix(e ast.Expr) (string, bool) {
	ic, ok := e.(*ast.CallExpr)
	if !ok || len(ic.Args) != 1 {
		return "", false
	}
	sel, ok := ic.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "TagArg" {
		return "", false
	}
	return literalPrefix(ic.Args[0])
}

func literalPrefix(e ast.Expr) (string, bool) {
	v, ok := unquote(e)
	if !ok || !strings.HasPrefix(v, "${") || strings.ContainsAny(v, ":=") {
		return "", false
	}
	return stripPrefix(v), true
}

func intLit(e ast.Expr) (int, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind.String() != "INT" {
		return 0, false
	}
	n, err := strconv.Atoi(lit.Value)
	return n, err == nil
}

func dedupBindings(in []binding) []binding {
	seen := map[string]bool{}
	var out []binding
	for _, b := range in {
		key := b.prefix + "|" + types.TypeString(b.typ, nil)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, b)
	}
	return out
}

const starterPkg = "go-spring.org/spring/starter"

// componentDecl is the statically read starter.Component(...) declaration of a
// package, when the starter has adopted one.
type componentDecl struct {
	name      string
	kind      string
	claims    []componentClaim
	configs   []types.Type
	hasSchema bool
	schema    *Node // set when hasSchema and the literal is readable
}

type componentClaim struct {
	prefix  string
	backend string
}

// findComponent reads the package's starter.Component(...) call without
// executing the package. It returns nil when the starter has not adopted the
// declaration yet.
func findComponent(p *packages.Package) *componentDecl {
	var out *componentDecl
	for _, file := range p.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || out != nil {
				return true
			}
			name, ok := starterCallName(p, call)
			if !ok || name != "Component" {
				return true
			}
			d := &componentDecl{}
			if len(call.Args) > 0 {
				d.name, _ = unquote(call.Args[0])
			}
			for _, arg := range call.Args[1:] {
				opt, ok := arg.(*ast.CallExpr)
				if !ok {
					continue
				}
				optName, ok := starterCallName(p, opt)
				if !ok {
					continue
				}
				switch optName {
				case "Kind":
					if len(opt.Args) > 0 {
						d.kind, _ = unquote(opt.Args[0])
					}
				case "Claims":
					if len(opt.Args) >= 2 {
						prefix, ok1 := unquote(opt.Args[0])
						backend, ok2 := unquote(opt.Args[1])
						if ok1 && ok2 {
							d.claims = append(d.claims, componentClaim{
								prefix:  stripPrefix(prefix),
								backend: backend,
							})
						}
					}
				case "Config":
					// Config[T]() — the type argument is the bound Config struct.
					if ie, ok := opt.Fun.(*ast.IndexExpr); ok {
						if t := p.TypesInfo.TypeOf(ie.Index); t != nil {
							d.configs = append(d.configs, t)
						}
					}
				case "ConfigSchema":
					if len(opt.Args) > 0 {
						d.hasSchema = true
						d.schema = schemaLiteral(opt.Args[0])
					}
				}
			}
			out = d
			return true
		})
	}
	return out
}

// starterCallName returns the called function's name when the call targets the
// starter metadata package, e.g. "Kind" for starter.Kind("lock").
func starterCallName(p *packages.Package, call *ast.CallExpr) (string, bool) {
	fun := call.Fun
	if ie, ok := fun.(*ast.IndexExpr); ok {
		fun = ie.X
	}
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	pkg, ok := p.TypesInfo.Uses[id].(*types.PkgName)
	if !ok || pkg.Imported().Path() != starterPkg {
		return "", false
	}
	return sel.Sel.Name, true
}

// checkComponent fails when the component declaration and the actual bindings
// disagree. The declaration is the identity/capability source, the bindings are
// the wiring source; neither may drift from the other.
func checkComponent(d *componentDecl, bindings []binding) error {
	if d.name == "" {
		return fmt.Errorf("starter.Component: component name is empty")
	}
	if err := checkNames(d); err != nil {
		return err
	}
	if d.hasSchema {
		if d.schema == nil {
			return fmt.Errorf("component %q: ConfigSchema literal is not statically readable", d.name)
		}
		if len(bindings) > 0 {
			return fmt.Errorf("component %q declares ConfigSchema and config bindings; a component is one or the other", d.name)
		}
		if len(d.claims) > 0 || len(d.configs) > 0 {
			return fmt.Errorf("component %q declares ConfigSchema together with Claims/Config", d.name)
		}
		return nil
	}
	if len(bindings) == 0 {
		return fmt.Errorf("component %q declares no config binding and no ConfigSchema", d.name)
	}
	for _, b := range bindings {
		if !hasClaim(d.claims, b.prefix, b.impl) {
			return fmt.Errorf("component %q: binding %q (backend %q) is not declared by starter.Claims", d.name, b.prefix, b.impl)
		}
		if !hasType(d.configs, b.typ) {
			return fmt.Errorf("component %q: bound type %s is not declared by starter.Config", d.name, types.TypeString(b.typ, nil))
		}
	}
	for _, c := range d.claims {
		if !hasBinding(bindings, c.prefix, c.backend) {
			return fmt.Errorf("component %q: starter.Claims %q (backend %q) has no matching binding", d.name, c.prefix, c.backend)
		}
	}
	for _, t := range d.configs {
		if !hasBindingType(bindings, t) {
			return fmt.Errorf("component %q: starter.Config %s has no matching binding", d.name, types.TypeString(t, nil))
		}
	}
	return nil
}

// checkNames enforces the configuration naming rule on a component's claims:
// every claim prefix is a framework root under spring. and lives in the
// component's own family, i.e. it is spring.<Kind> or a descendant of it. The
// rule replaces the family-shape checks that config-namespace used to run as an
// after-the-fact script for Component-enabled starters.
func checkNames(d *componentDecl) error {
	if d.kind == "" {
		return fmt.Errorf("component %q: starter.Kind is required", d.name)
	}
	root := "spring." + d.kind
	for _, c := range d.claims {
		if !strings.HasPrefix(c.prefix, "spring.") {
			return fmt.Errorf("component %q: claim prefix %q is not a framework root under spring.", d.name, c.prefix)
		}
		if c.prefix != root && !strings.HasPrefix(c.prefix, root+".") {
			return fmt.Errorf("component %q: claim prefix %q is not under %s", d.name, c.prefix, root)
		}
	}
	return nil
}

// applyClaimBackends fills a root binding's backend from the component's
// claim. conf.Bind has no place for the discriminator the way
// conf.BindByBackend does, so a capability component that binds one struct at
// its prefix gets the backend from its own starter.Claims declaration; without
// this join the Claims cross-check would reject it.
func applyClaimBackends(comp *componentDecl, bindings []binding) []binding {
	if comp == nil {
		return bindings
	}
	for i := range bindings {
		if bindings[i].impl != "" {
			continue
		}
		for _, c := range comp.claims {
			if c.prefix == bindings[i].prefix && c.backend != "" {
				bindings[i].impl = c.backend
				break
			}
		}
	}
	return bindings
}

func hasClaim(claims []componentClaim, prefix, backend string) bool {
	for _, c := range claims {
		if c.prefix == prefix && c.backend == backend {
			return true
		}
	}
	return false
}

func hasBinding(bindings []binding, prefix, impl string) bool {
	for _, b := range bindings {
		if b.prefix == prefix && b.impl == impl {
			return true
		}
	}
	return false
}

func hasType(ts []types.Type, want types.Type) bool {
	for _, t := range ts {
		if types.Identical(t, want) {
			return true
		}
	}
	return false
}

func hasBindingType(bindings []binding, want types.Type) bool {
	for _, b := range bindings {
		if types.Identical(b.typ, want) {
			return true
		}
	}
	return false
}

// schemaLiteral converts a &starter.Schema{...} literal into a Node. It reads
// only literal field values (including adjacent string concatenation); a shape
// computed at runtime is a generator limitation, not a silent fallback.
func schemaLiteral(e ast.Expr) *Node {
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		e = u.X
	}
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	n := &Node{SchemaURL: schemaURL}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "Title":
			n.Title, _ = unquoteString(kv.Value)
		case "Type":
			n.Type, _ = unquoteString(kv.Value)
		case "Description":
			n.Description, _ = unquoteString(kv.Value)
		case "Const":
			if s, ok := unquoteString(kv.Value); ok {
				n.Const = s
			}
		case "Required":
			n.Required = stringLiterals(kv.Value)
		case "Properties":
			n.Properties = schemaProperties(kv.Value)
		}
	}
	return n
}

func schemaProperties(e ast.Expr) map[string]*Node {
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	out := map[string]*Node{}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := unquote(kv.Key)
		if !ok {
			continue
		}
		out[key] = schemaLiteral(kv.Value)
	}
	return out
}

func stringLiterals(e ast.Expr) []string {
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(lit.Elts))
	for _, elt := range lit.Elts {
		if s, ok := unquoteString(elt); ok {
			out = append(out, s)
		}
	}
	return out
}

// unquoteString folds adjacent string literals ("a" + "b") and unquotes the
// result, so a long description can wrap across source lines.
func unquoteString(e ast.Expr) (string, bool) {
	if b, ok := e.(*ast.BinaryExpr); ok {
		if b.Op != token.ADD {
			return "", false
		}
		l, ok1 := unquoteString(b.X)
		r, ok2 := unquoteString(b.Y)
		if !ok1 || !ok2 {
			return "", false
		}
		return l + r, true
	}
	return unquote(e)
}

// docRow is one row of a USAGE config table. keys may hold more than one key
// when the writer merged rows (e.g. "read-timeout / write-timeout").
type docRow struct {
	keys []string
	typ  string
	def  string
}

// checkDocs verifies a hand-written USAGE config table against the derived
// schema. The table is curated prose — it may merge rows and omit keys — so
// only a contradiction (a matched key whose type or default disagrees) fails;
// schema keys the table does not document are reported as warnings.
func checkDocs(path string, root *Node) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	rows := parseConfigTable(string(data))
	if len(rows) == 0 {
		return fmt.Errorf("%s: no config table with Key/Type/Default columns found", path)
	}
	props := configKeys(root)

	matched := 0
	documented := map[string]bool{}
	var problems []string
	for _, r := range rows {
		for _, k := range r.keys {
			n, ok := props[k]
			if !ok {
				continue
			}
			matched++
			documented[k] = true
			if r.typ != "" && r.typ != schemaType(n) {
				problems = append(problems, fmt.Sprintf("key %q: type %q in docs, %q in schema", k, r.typ, schemaType(n)))
			}
			if !defaultMatches(n, r.def) {
				problems = append(problems, fmt.Sprintf("key %q: default %q in docs, %q in schema", k, r.def, schemaDefault(n)))
			}
		}
	}

	var missing []string
	for k, n := range props {
		// Object nodes are documented as dotted children (tls.*), not by their
		// own name.
		if !documented[k] && n.Type != "object" {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)

	fmt.Printf("docs: %s\n", path)
	fmt.Printf("matched %d schema key(s)\n", matched)
	if len(missing) > 0 {
		fmt.Printf("undocumented schema keys (warning): %s\n", strings.Join(missing, ", "))
	}
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Println("  " + p)
		}
		return fmt.Errorf("%s: %d config table mismatch(es)", path, len(problems))
	}
	if len(missing) > 0 {
		fmt.Println("docs: ok (warnings only)")
	} else {
		fmt.Println("docs: ok")
	}
	return nil
}

// parseConfigTable returns the rows of the first markdown table whose header has
// Key, Type and Default columns.
func parseConfigTable(md string) []docRow {
	lines := strings.Split(md, "\n")
	for i, line := range lines {
		header := splitRow(line)
		ki := indexOfAnyFold(header, "Key", "Segment")
		ti, di := indexOfFold(header, "Type"), indexOfFold(header, "Default")
		if ki < 0 || ti < 0 || di < 0 {
			continue
		}
		var out []docRow
		for _, l := range lines[i+1:] {
			cells := splitRow(l)
			if len(cells) == 0 {
				break
			}
			if isSeparatorRow(cells) {
				continue
			}
			if max(ki, ti, di) >= len(cells) {
				continue
			}
			keys := backtickedKeys(cells[ki])
			if len(keys) == 0 {
				continue
			}
			out = append(out, docRow{
				keys: keys,
				typ:  cleanCell(cells[ti]),
				def:  cleanCell(cells[di]),
			})
		}
		return out
	}
	return nil
}

func splitRow(line string) []string {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "|") {
		return nil
	}
	line = strings.TrimSuffix(line, "|")
	parts := strings.Split(line, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func isSeparatorRow(cells []string) bool {
	for _, c := range cells {
		if strings.Trim(c, "-: ") != "" {
			return false
		}
	}
	return true
}

func indexOfAnyFold(cells []string, names ...string) int {
	for _, name := range names {
		if i := indexOfFold(cells, name); i >= 0 {
			return i
		}
	}
	return -1
}

func indexOfFold(cells []string, name string) int {
	for i, c := range cells {
		if strings.EqualFold(c, name) {
			return i
		}
	}
	return -1
}

var backtick = regexp.MustCompile("`([^`]+)`")

func backtickedKeys(cell string) []string {
	var out []string
	for _, m := range backtick.FindAllStringSubmatch(cell, -1) {
		out = append(out, m[1])
	}
	return out
}

func cleanCell(s string) string {
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ReplaceAll(s, "*", "")
	return strings.TrimSpace(s)
}

// configKeys returns the keys documented by a config table: the root's own
// properties plus, for a capability/instance schema, the properties of each
// entry.
func configKeys(n *Node) map[string]*Node {
	out := map[string]*Node{}
	add := func(m map[string]*Node) {
		for k, v := range m {
			if _, ok := out[k]; !ok {
				out[k] = v
			}
		}
	}
	add(n.Properties)
	if ap, ok := n.Additional.(*Node); ok {
		add(ap.Properties)
	}
	return out
}

func schemaType(n *Node) string {
	if n.Duration {
		return "duration"
	}
	switch n.Type {
	case "boolean":
		return "bool"
	case "integer":
		return "int"
	default:
		return n.Type
	}
}

func schemaDefault(n *Node) string {
	if !n.HasDefault {
		return ""
	}
	switch v := n.Default.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

func defaultMatches(n *Node, doc string) bool {
	doc = strings.TrimSpace(doc)
	switch doc {
	case "", "—", "-":
		doc = ""
	case `""`:
		doc = ""
	case "false", "FALSE":
		doc = "false"
	case "true", "TRUE":
		doc = "true"
	}
	return doc == schemaDefault(n)
}

func applyExpr(n *Node, expr string) {
	// Each expr may carry one or more bounds; test them independently.
	if m := geExpr.FindStringSubmatch(expr); m != nil {
		if f, ok := atof(m[1]); ok {
			n.Minimum = &f
		}
	}
	if m := gtExpr.FindStringSubmatch(expr); m != nil {
		if f, ok := atof(m[1]); ok {
			n.ExclusiveMinimum = &f
		}
	}
	if m := leExpr.FindStringSubmatch(expr); m != nil {
		if f, ok := atof(m[1]); ok {
			n.Maximum = &f
		}
	}
	if m := ltExpr.FindStringSubmatch(expr); m != nil {
		if f, ok := atof(m[1]); ok {
			n.ExclusiveMaximum = &f
		}
	}
	if m := minItemsExpr.FindStringSubmatch(expr); m != nil {
		if i, err := strconv.Atoi(m[1]); err == nil {
			// len($) > N means at least N+1 items.
			i++
			n.MinItems = &i
		}
	}
}

func atof(s string) (float64, bool) {
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

func intPtr(i int) *int { return &i }

func structNode(t types.Type, docs map[types.Object]string) *Node {
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return &Node{Type: "object"}
	}
	props := map[string]*Node{}
	var required []string
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if !f.Exported() {
			continue
		}
		tag, expr := reflectTags(st.Tag(i))
		if f.Anonymous() && tag == "" {
			child := structNode(f.Type(), docs)
			for k, v := range child.Properties {
				props[k] = v
			}
			required = append(required, child.Required...)
			continue
		}
		if tag == "" {
			continue
		}
		key, def, hasDef := parseTag(tag)
		if key == "" {
			continue
		}
		node := typeNode(f.Type(), docs)
		node.Description = docs[f]
		if hasDef {
			if d, ok := normalizeDefault(f.Type(), def); ok {
				node.Default, node.HasDefault = d, true
			}
		}
		consts := constValues(expr)
		switch {
		case len(consts) == 1:
			node.Const = consts[0]
			if !hasDef {
				required = append(required, key)
			}
		case len(consts) > 1:
			node.Enum = consts
			if !hasDef {
				required = append(required, key)
			}
		}
		if notEmptyExpr.MatchString(expr) {
			node.MinLength = intPtr(1)
			required = append(required, key)
		}
		if minItemsExpr.MatchString(expr) {
			// A missing slice binds empty, which the expr rejects.
			required = append(required, key)
		}
		applyExpr(node, expr)
		props[key] = node
	}
	return &Node{Type: "object", Properties: props, Required: dedup(required)}
}

// constValues returns every non-empty literal compared with equality in expr.
// One value is a const; more than one (a chain of "|| $ == 'x'" checks) is an
// enum. Duplicate occurrences keep their first position.
func constValues(expr string) []string {
	matches := constExpr.FindAllStringSubmatch(expr, -1)
	values := make([]string, 0, len(matches))
	seen := map[string]bool{}
	for _, m := range matches {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		values = append(values, m[1])
	}
	return values
}

func typeNode(t types.Type, docs map[types.Object]string) *Node {
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		return typeNode(ptr.Elem(), docs)
	}
	if isDuration(t) {
		return &Node{Type: "string", Duration: true}
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return &Node{Type: "boolean"}
		case u.Info()&types.IsInteger != 0:
			return &Node{Type: "integer"}
		case u.Info()&types.IsFloat != 0:
			return &Node{Type: "number"}
		default:
			return &Node{Type: "string"}
		}
	case *types.Slice:
		return &Node{Type: "array", Items: typeNode(u.Elem(), docs)}
	case *types.Array:
		return &Node{Type: "array", Items: typeNode(u.Elem(), docs)}
	case *types.Map:
		return &Node{Type: "object"}
	case *types.Struct:
		return structNode(t, docs)
	}
	return &Node{Type: "unknown"}
}

func normalizeDefault(t types.Type, def string) (any, bool) {
	t = types.Unalias(t)
	if isDuration(t) {
		if def == "" {
			return "0", true
		}
		return def, true
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			b, err := strconv.ParseBool(def)
			if err != nil {
				return false, true
			}
			return b, true
		case u.Info()&types.IsInteger != 0:
			i, err := strconv.ParseInt(def, 0, 64)
			if err != nil {
				return int64(0), true
			}
			return i, true
		case u.Info()&types.IsFloat != 0:
			f, err := strconv.ParseFloat(def, 64)
			if err != nil {
				return float64(0), true
			}
			return f, true
		default:
			return def, true
		}
	}
	return nil, false
}

func parseTag(tag string) (key, def string, hasDef bool) {
	body := strings.TrimPrefix(tag, "${")
	body = strings.TrimSuffix(body, "}")
	if i := strings.Index(body, ":="); i >= 0 {
		return strings.TrimSpace(body[:i]), strings.TrimSpace(body[i+2:]), true
	}
	return strings.TrimSpace(body), "", false
}

func reflectTags(raw string) (value, expr string) {
	raw = strings.Trim(raw, "`")
	if raw == "" {
		return "", ""
	}
	tag := reflect.StructTag(raw)
	return tag.Get("value"), tag.Get("expr")
}

func dedup(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func buildSchema(bindings []binding, docs map[types.Object]string) *Node {
	entries := make([]*Node, len(bindings))
	for i, b := range bindings {
		e := structNode(b.typ, docs)
		if b.impl != "" {
			if backend, ok := e.Properties["backend"]; ok {
				backend.Const = b.impl
			} else {
				// The discriminator is the binding's, not a field of the bound
				// Config: BindByBackend reads it through its own probe, so a
				// dialect Config stays embeddable by other prefixes (e.g. the
				// seata datasource embedding the mysql Config).
				e.Properties["backend"] = &Node{
					Type:        "string",
					Const:       b.impl,
					Description: "Backend names this instance's implementation; only backend=" + b.impl + " entries are claimed by this starter.",
				}
			}
			e.Required = dedup(append(e.Required, "backend"))
		}
		entries[i] = e
	}
	if len(bindings) == 1 {
		b := bindings[0]
		root := &Node{SchemaURL: schemaURL, Type: "object", Title: b.prefix}
		if b.mode == "entries" {
			root.Additional = entries[0]
		} else {
			root.Properties = entries[0].Properties
			root.Required = entries[0].Required
		}
		return root
	}
	root := &Node{SchemaURL: schemaURL, Type: "object", Title: commonPrefix(bindings), Properties: map[string]*Node{}, Additional: false}
	for i, b := range bindings {
		key := b.prefix[strings.LastIndex(b.prefix, ".")+1:]
		child := &Node{Type: "object", Description: b.prefix}
		if b.mode == "entries" {
			child.Additional = entries[i]
		} else {
			child.Properties = entries[i].Properties
			child.Required = entries[i].Required
		}
		root.Properties[key] = child
	}
	return root
}

func commonPrefix(bindings []binding) string {
	prefixes := make([][]string, len(bindings))
	for i, b := range bindings {
		prefixes[i] = strings.Split(b.prefix, ".")
	}
	common := prefixes[0]
	for _, p := range prefixes[1:] {
		n := 0
		for n < len(common) && n < len(p) && common[n] == p[n] {
			n++
		}
		common = common[:n]
	}
	return strings.Join(common, ".")
}

// mergeDescriptions keeps an existing object-level description: prose for a
// whole block ("Outbound instances: ...") cannot be derived from the code.
func mergeDescriptions(gen, hand *Node) {
	if gen == nil || hand == nil {
		return
	}
	if hand.Description != "" && (gen.Description == "" || len(gen.Properties) > 0 || gen.Additional != nil) {
		gen.Description = hand.Description
	}
	for k, g := range gen.Properties {
		mergeDescriptions(g, hand.Properties[k])
	}
	if ge, ok := gen.Additional.(*Node); ok {
		if he, ok := hand.Additional.(*Node); ok {
			mergeDescriptions(ge, he)
		}
	}
}

func readSchema(path string) *Node {
	raw, err := os.ReadFile(path)
	if err != nil {
		return &Node{Type: "object"}
	}
	var n Node
	if err := json.Unmarshal(raw, &n); err != nil {
		fail(err)
	}
	return &n
}

type report struct {
	missing, extra []string
	typeDiff       []string
	defDiff        []string
	constDiff      []string
	enumDiff       []string
	reqDiff        []string
	constraintDiff []string
	genDesc        int
	handDesc       int
	exactDesc      int
	nestedDiff     int
	fatal          bool
}

func diff(path string, gen, hand *Node) {
	r := &report{}
	r.compare("", gen, hand)
	fmt.Printf("schema: %s\n", path)
	fmt.Printf("keys: missing=%v extra=%v\n", r.missing, r.extra)
	fmt.Printf("type: %v\n", orNone(r.typeDiff))
	fmt.Printf("default: %v\n", orNone(r.defDiff))
	fmt.Printf("const: %v\n", orNone(r.constDiff))
	fmt.Printf("enum: %v\n", orNone(r.enumDiff))
	fmt.Printf("required: %v\n", orNone(r.reqDiff))
	fmt.Printf("constraints: %v\n", orNone(r.constraintDiff))
	fmt.Printf("descriptions: gen=%d hand=%d exact=%d\n", r.genDesc, r.handDesc, r.exactDesc)
	if r.nestedDiff > 0 {
		fmt.Printf("nested properties differing at %d object(s)\n", r.nestedDiff)
	}
	if *checkFlag {
		if r.fatal {
			fmt.Println("check: FAILED (missing/type/const/enum/default conflict)")
			os.Exit(1)
		}
		fmt.Println("check: ok (only warnings)")
	}
}

func (r *report) compare(path string, gen, hand *Node) {
	if gen == nil || hand == nil {
		return
	}
	keys := map[string]bool{}
	for k := range gen.Properties {
		keys[k] = true
	}
	for k := range hand.Properties {
		keys[k] = true
	}
	var sorted []string
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		g, h := gen.Properties[k], hand.Properties[k]
		full := joinPath(path, k)
		switch {
		case h == nil:
			r.extra = append(r.extra, full)
			continue
		case g == nil:
			r.missing = append(r.missing, full)
			r.fatal = true
			continue
		}
		if g.Type != h.Type {
			r.typeDiff = append(r.typeDiff, fmt.Sprintf("%s gen=%s hand=%s", full, g.Type, h.Type))
			r.fatal = true
		}
		defEq := fmt.Sprintf("%v/%v", g.Default, g.HasDefault) == fmt.Sprintf("%v/%v", h.Default, h.HasDefault)
		if g.Duration && g.HasDefault && h.HasDefault && fmt.Sprint(g.Default) == "0" && fmt.Sprint(h.Default) == "" {
			defEq = true
		}
		if !defEq {
			r.defDiff = append(r.defDiff, fmt.Sprintf("%s gen=%v hand=%v", full, g.Default, h.Default))
			if g.HasDefault && h.HasDefault {
				r.fatal = true
			}
		}
		if g.Const != h.Const {
			r.constDiff = append(r.constDiff, fmt.Sprintf("%s gen=%q hand=%q", full, g.Const, h.Const))
			r.fatal = true
		}
		if strings.Join(g.Enum, ",") != strings.Join(h.Enum, ",") {
			r.enumDiff = append(r.enumDiff, fmt.Sprintf("%s gen=%v hand=%v", full, g.Enum, h.Enum))
			r.fatal = true
		}
		if diffConstraint(g, h) {
			r.constraintDiff = append(r.constraintDiff, fmt.Sprintf("%s gen=%s hand=%s", full, constraints(g), constraints(h)))
		}
		if strings.Join(g.Required, ",") != strings.Join(h.Required, ",") {
			r.reqDiff = append(r.reqDiff, fmt.Sprintf("%s gen=%v hand=%v", full, g.Required, h.Required))
		}
		if g.Description != "" {
			r.genDesc++
		}
		if h.Description != "" {
			r.handDesc++
			if norm(g.Description) == norm(h.Description) {
				r.exactDesc++
			}
		}
		if g.Type == "object" && len(g.Properties) > 0 {
			r.nestedDiff++
		}
		if g.Type == "object" {
			r.compare(full, g, h)
		}
	}
	if strings.Join(gen.Required, ",") != strings.Join(hand.Required, ",") {
		r.reqDiff = append(r.reqDiff, fmt.Sprintf("%s gen=%v hand=%v", orRoot(path), gen.Required, hand.Required))
	}
	// additionalProperties shape: an entries root vs a plain object.
	ge, he := gen.Additional, hand.Additional
	if _, ok := ge.(*Node); ok {
		if hn, ok := he.(*Node); ok {
			r.compare(path+"[]", ge.(*Node), hn)
		} else if he == nil {
			r.missing = append(r.missing, path+"[]")
		}
	}
}

func joinPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func orRoot(path string) string {
	if path == "" {
		return "(root)"
	}
	return path
}

func diffConstraint(g, h *Node) bool {
	return fmtPtr(g.Minimum) != fmtPtr(h.Minimum) ||
		fmtPtr(g.ExclusiveMinimum) != fmtPtr(h.ExclusiveMinimum) ||
		fmtPtr(g.Maximum) != fmtPtr(h.Maximum) ||
		fmtPtr(g.ExclusiveMaximum) != fmtPtr(h.ExclusiveMaximum) ||
		fmtIntPtr(g.MinItems) != fmtIntPtr(h.MinItems) ||
		fmtIntPtr(g.MinLength) != fmtIntPtr(h.MinLength)
}

func constraints(n *Node) string {
	return fmt.Sprintf("min=%s>%s max=%s<%s items=%s len=%s",
		fmtPtr(n.Minimum), fmtPtr(n.ExclusiveMinimum), fmtPtr(n.Maximum),
		fmtPtr(n.ExclusiveMaximum), fmtIntPtr(n.MinItems), fmtIntPtr(n.MinLength))
}

func fmtPtr(p *float64) string {
	if p == nil {
		return "-"
	}
	return strconv.FormatFloat(*p, 'g', -1, 64)
}

func fmtIntPtr(p *int) string {
	if p == nil {
		return "-"
	}
	return strconv.Itoa(*p)
}

func orNone(v []string) any {
	if len(v) == 0 {
		return "none"
	}
	return v
}

// stripVerbosity removes the shared gs -v/--verbose flags, returning the level
// and the remaining arguments.
func stripVerbosity(args []string) (int, []string) {
	level := 0
	rest := make([]string, 0, len(args))
	for _, a := range args {
		switch {
		case a == "--verbose":
			level++
		case strings.HasPrefix(a, "--verbose="):
			if n, err := strconv.Atoi(a[len("--verbose="):]); err == nil {
				level += n
			}
		case len(a) >= 2 && a[0] == '-' && strings.Trim(a[1:], "v") == "":
			level += len(a) - 1
		default:
			rest = append(rest, a)
		}
	}
	return level, rest
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gs-schema:", err)
	os.Exit(1)
}
