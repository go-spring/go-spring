/*
 * Copyright 2024 The Go-Spring Authors.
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

package conf_test

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

func TestProperties_Load(t *testing.T) {

	t.Run("success", func(t *testing.T) {
		p, err := conf.Load(context.Background(), "./testdata/config/app.properties")
		assert.That(t, err).Nil()
		assert.That(t, p.Data()).Equal(map[string]string{
			"properties.list[0]":          "1",
			"properties.list[1]":          "2",
			"properties.obj.list[0].age":  "4",
			"properties.obj.list[0].name": "tom",
			"properties.obj.list[1].age":  "2",
			"properties.obj.list[1].name": "jerry",
		})
	})

	t.Run("file not exist", func(t *testing.T) {
		_, err := conf.Load(context.Background(), "./testdata/config/xxx.yml")
		assert.Error(t, err).Matches("no such file or directory")
	})

	t.Run("unsupported ext", func(t *testing.T) {
		_, err := conf.Load(context.Background(), "./testdata/config/app.unknown")
		assert.Error(t, err).Matches("unsupported config format")
	})

	t.Run("syntax error", func(t *testing.T) {
		_, err := conf.Load(context.Background(), "./testdata/config/err.yaml")
		assert.Error(t, err).Matches("did not find expected node content")
	})
}

func TestProperties_Resolve(t *testing.T) {

	t.Run("nil storage", func(t *testing.T) {
		_, err := conf.Resolve(nil, "${a.b.c}")
		assert.Error(t, err).Matches("p cannot be nil")
	})

	t.Run("success", func(t *testing.T) {
		p := flatten.MapProperties(map[string]any{
			"a.b.c": []string{"3"},
		})

		s, err := conf.Resolve(p, "${a.b.c[0]}")
		assert.That(t, err).Nil()
		assert.That(t, s).Equal("3")
	})

	t.Run("success with default", func(t *testing.T) {
		p := flatten.MapProperties(map[string]any{
			"a.b.c": []string{"3"},
		})
		s, err := conf.Resolve(p, "${x:=${a.b.c[0]}}")
		assert.That(t, err).Nil()
		assert.That(t, s).Equal("3")
	})

	t.Run("key with default", func(t *testing.T) {
		p := flatten.NewProperties(nil)
		s, err := conf.Resolve(p, "${a.b.c:=123}")
		assert.That(t, err).Nil()
		assert.That(t, s).Equal("123")
	})

	t.Run("key not exist", func(t *testing.T) {
		p := flatten.NewProperties(nil)
		_, err := conf.Resolve(p, "${a.b.c}")
		assert.Error(t, err).Matches("property \"a.b.c\" is not set")
	})

	t.Run("circular reference", func(t *testing.T) {
		p := flatten.MapProperties(map[string]any{
			"a": "${b}",
			"b": "${a}",
		})
		_, err := conf.Resolve(p, "${a}")
		assert.Error(t, err).Matches("circular property reference \"a\"")
	})

	t.Run("same reference repeated", func(t *testing.T) {
		p := flatten.MapProperties(map[string]any{
			"a": "1",
		})
		s, err := conf.Resolve(p, "${a}-${a}")
		assert.That(t, err).Nil()
		assert.That(t, s).Equal("1-1")
	})

	t.Run("reference depth exceeded", func(t *testing.T) {
		m := make(map[string]any)
		for i := range 120 {
			m[fmt.Sprintf("a%d", i)] = fmt.Sprintf("${a%d}", i+1)
		}
		m["a120"] = "ok"
		p := flatten.MapProperties(m)
		_, err := conf.Resolve(p, "${a0}")
		assert.Error(t, err).Matches("property reference depth exceeds 100")
	})

	t.Run("missing bracket", func(t *testing.T) {
		p := flatten.MapProperties(map[string]any{
			"a.b.c": []string{"3"},
		})
		_, err := conf.Resolve(p, "${a.b.c")
		assert.Error(t, err).Matches("invalid syntax: unmatched braces in '\\${a.b.c'")
	})
}

// TestPropertiesStorage verifies the flatten.Storage seam that conf binds
// against: hierarchical data is flattened into indexed leaf keys, prefix keys
// report Exists, and map/slice discovery returns the child structure.
func TestPropertiesStorage(t *testing.T) {
	p := flatten.MapProperties(map[string]any{
		"a.b.c": []string{"4", "5"},
		"a.b.d": "x",
	})

	assert.That(t, p.Data()).Equal(map[string]string{
		"a.b.c[0]": "4",
		"a.b.c[1]": "5",
		"a.b.d":    "x",
	})

	t.Run("exists", func(t *testing.T) {
		assert.That(t, p.Exists("a")).True()     // prefix of deeper keys
		assert.That(t, p.Exists("a.b")).True()   // prefix of deeper keys
		assert.That(t, p.Exists("a.b.c")).True() // prefix of indexed keys
		assert.That(t, p.Exists("a.b.c[0]")).True()
		assert.That(t, p.Exists("a.b.d")).True()  // exact leaf key
		assert.That(t, p.Exists("a.b.e")).False() // no such key
	})

	t.Run("value", func(t *testing.T) {
		v, ok := p.Value("a.b.c[0]")
		assert.That(t, ok).True()
		assert.That(t, v).Equal("4")

		_, ok = p.Value("a.b.c") // slice node, not a leaf
		assert.That(t, ok).False()
	})

	t.Run("map keys", func(t *testing.T) {
		keys := make(map[string]struct{})
		assert.That(t, p.MapKeys("a.b", keys)).True()
		assert.That(t, keys).Equal(map[string]struct{}{"c": {}, "d": {}})

		keys = make(map[string]struct{})
		assert.That(t, p.MapKeys("a.b.e", keys)).False()
		assert.That(t, len(keys)).Equal(0)
	})

	t.Run("slice entries", func(t *testing.T) {
		entries := make(map[string]string)
		assert.That(t, p.SliceEntries("a.b.c", entries)).True()
		assert.That(t, entries).Equal(map[string]string{
			"a.b.c[0]": "4",
			"a.b.c[1]": "5",
		})

		entries = make(map[string]string)
		assert.That(t, p.SliceEntries("a.b.d", entries)).False() // leaf, not a slice
		assert.That(t, len(entries)).Equal(0)
	})
}

type bindEachConfig struct {
	Port int `value:"${port:=0}"`
}

func TestBindEach(t *testing.T) {

	t.Run("empty map", func(t *testing.T) {
		p := flatten.NewProperties(nil)
		calls := 0
		err := conf.BindEach(p, "${servers:=}", func(name string, c bindEachConfig) error {
			calls++
			return nil
		})
		assert.That(t, err).Nil()
		assert.That(t, calls).Equal(0)
	})

	t.Run("multiple entries", func(t *testing.T) {
		p := flatten.MapProperties(map[string]any{
			"servers": map[string]any{
				"a": map[string]any{"port": 1},
				"b": map[string]any{"port": 2},
			},
		})
		got := make(map[string]int)
		err := conf.BindEach(p, "${servers}", func(name string, c bindEachConfig) error {
			got[name] = c.Port
			return nil
		})
		assert.That(t, err).Nil()
		assert.That(t, got).Equal(map[string]int{"a": 1, "b": 2})
	})

	t.Run("missing table is no entries", func(t *testing.T) {
		p := flatten.NewProperties(nil)
		calls := 0
		err := conf.BindEach(p, "${servers}", func(name string, c bindEachConfig) error {
			calls++
			return nil
		})
		assert.That(t, err).Nil()
		assert.That(t, calls).Equal(0)
	})

	t.Run("table with no visible entry is no entries", func(t *testing.T) {
		// only the family-level key is set; the binder sees a view without it
		src := flatten.NewProperties(nil)
		src.Set("servers.default-driver", "hook")
		p := flatten.WithoutMapKeys(src, "servers", []string{"default-driver"})
		calls := 0
		err := conf.BindEach(p, "${servers}", func(name string, c bindEachConfig) error {
			calls++
			return nil
		})
		assert.That(t, err).Nil()
		assert.That(t, calls).Equal(0)
	})

	t.Run("incomplete entry is still an error", func(t *testing.T) {
		// PortValue has no default, so an entry that lacks it fails to bind
		type strictConfig struct {
			PortValue int `value:"${port}"`
		}
		p := flatten.MapProperties(map[string]any{
			"servers": map[string]any{
				"a": map[string]any{},
			},
		})
		err := conf.BindEach(p, "${servers}", func(name string, c strictConfig) error {
			return nil
		})
		assert.Error(t, err).Matches(`property "servers.a.port" is not set`)
	})

	t.Run("fn error aborts the loop", func(t *testing.T) {
		p := flatten.MapProperties(map[string]any{
			"servers": map[string]any{
				"a": map[string]any{"port": 1},
				"b": map[string]any{"port": 2},
			},
		})
		calls := 0
		err := conf.BindEach(p, "${servers}", func(name string, c bindEachConfig) error {
			calls++
			return fmt.Errorf("boom")
		})
		assert.Error(t, err).Matches(`entry "\w+" failed: boom`)
		assert.That(t, calls).Equal(1) // first error aborts, remaining entries are skipped
	})
}

func BenchmarkResolve(b *testing.B) {
	const src = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

	data := make([]byte, 2000)
	for i := range len(data) {
		data[i] = src[rand.Intn(len(src))]
	}
	s := string(data)

	b.Run("contains", func(b *testing.B) {
		for b.Loop() {
			_ = strings.Contains(s, "${")
		}
	})

	p := flatten.NewProperties(nil)
	b.Run("resolve", func(b *testing.B) {
		for b.Loop() {
			_, _ = conf.Resolve(p, s)
		}
	})
}

type nilConverterTarget struct{}

func TestBindRejectsMultipleTags(t *testing.T) {
	p := flatten.MapProperties(map[string]any{"a.x": "1"})
	var c struct {
		X string `value:"${x}"`
	}
	err := conf.Bind(p, &c, "${a}", "${a}")
	assert.Error(t, err).Matches("conf: bind accepts at most one tag, got 2")
}

func TestRegisterNilConverter(t *testing.T) {
	var fn conf.Converter[nilConverterTarget]
	assert.Panic(t, func() {
		conf.RegisterConverter(fn)
	}, "converter for type .* cannot be nil")
}

func TestRegisterNilValidateFunc(t *testing.T) {
	const name = "nilValidateFuncForTest"
	var fn conf.ValidateFunc[int]
	assert.Panic(t, func() {
		conf.RegisterValidateFunc(name, fn)
	}, "validate function nilValidateFuncForTest cannot be nil")
}

func TestRegisterValidateFuncEmptyName(t *testing.T) {
	assert.Panic(t, func() {
		conf.RegisterValidateFunc("", func(int) (bool, error) { return true, nil })
	}, "validate function name cannot be empty")
}

func TestRegisterValidateFuncDuplicateName(t *testing.T) {
	const name = "dupValidateFuncForTest"
	conf.RegisterValidateFunc(name, func(int) (bool, error) { return true, nil })
	assert.Panic(t, func() {
		conf.RegisterValidateFunc(name, func(int) (bool, error) { return true, nil })
	}, "validate function "+name+" already exists")
}

type dupConverterTarget struct{}

func TestRegisterDuplicateConverter(t *testing.T) {
	conf.RegisterConverter(func(string) (dupConverterTarget, error) { return dupConverterTarget{}, nil })

	assert.Panic(t, func() {
		conf.RegisterConverter(func(string) (dupConverterTarget, error) { return dupConverterTarget{}, nil })
	}, "converter for type .* already exists")
}

// entry is the shape BindByBackend binds a selected instance into.
type entry struct {
	Backend string `value:"${backend}" expr:"$ == 'alpha'"`
	Addr    string `value:"${addr}" expr:"$ != ''"`
	Level   int    `value:"${level:=0}"`
}

// TestBindByBackendSelectsByField pins the selective binding: only entries
// whose backend matches are bound (and therefore validated); the other
// backend's entry is never validated against entry's schema.
func TestBindByBackendSelectsByField(t *testing.T) {
	p := flatten.NewProperties(map[string]string{
		"spring.x.instances.one.backend": "alpha",
		"spring.x.instances.one.addr":    "10.0.0.1",
		"spring.x.instances.one.level":   "3",
		// beta's incomplete shape must never be validated against entry.
		"spring.x.instances.two.backend": "beta",
	})

	got, err := conf.BindByBackend[entry](p, "${spring.x.instances}", "alpha")
	assert.That(t, err).Nil()
	assert.Number(t, len(got)).Equal(1)
	assert.String(t, got["one"].Backend).Equal("alpha")
	assert.String(t, got["one"].Addr).Equal("10.0.0.1")
	assert.Number(t, got["one"].Level).Equal(3)
}

// TestBindByBackendRequiresTheField pins the discriminator's presence: an entry
// without `backend` is a wiring error, not a silent skip (that is also what
// catches the pre-backend key shape on upgrade).
func TestBindByBackendRequiresTheField(t *testing.T) {
	p := flatten.NewProperties(map[string]string{
		"spring.x.instances.one.addr": "10.0.0.1",
	})
	_, err := conf.BindByBackend[entry](p, "${spring.x.instances}", "alpha")
	assert.Error(t, err).Matches("backend is required")
}

// TestBindByBackendValidatesSelectedEntries pins the other half: a selected
// entry is bound for real, so its own required fields and expr tags apply.
func TestBindByBackendValidatesSelectedEntries(t *testing.T) {
	p := flatten.NewProperties(map[string]string{
		"spring.x.instances.one.backend": "alpha", // missing addr
	})
	_, err := conf.BindByBackend[entry](p, "${spring.x.instances}", "alpha")
	assert.Error(t, err).Matches("addr")
}

// TestBindByBackendEmptyTable pins the empty case and the tag format check.
func TestBindByBackendEmptyTable(t *testing.T) {
	p := flatten.NewProperties(nil)
	got, err := conf.BindByBackend[entry](p, "${spring.x.instances}", "alpha")
	assert.That(t, err).Nil()
	assert.Number(t, len(got)).Equal(0)

	_, err = conf.BindByBackend[entry](p, "spring.x.instances", "alpha")
	assert.Error(t, err).Matches("must be of the form")
}

// TestBindByBackendRejectsBadArguments pins the boundary checks: an empty
// backend name would otherwise silently claim nothing (every entry skips), and
// a nil storage must fail with an error rather than panic on Exists.
func TestBindByBackendRejectsBadArguments(t *testing.T) {
	p := flatten.NewProperties(nil)
	_, err := conf.BindByBackend[entry](p, "${spring.x.instances}", "")
	assert.Error(t, err).Matches("non-empty name")

	var nilStorage flatten.Storage
	_, err = conf.BindByBackend[entry](nilStorage, "${spring.x.instances}", "alpha")
	assert.Error(t, err).Matches("cannot be nil")
}
