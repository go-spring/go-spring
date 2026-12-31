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

package starter_test

import (
	"reflect"
	"testing"

	"go-spring.org/spring/starter"
	"go-spring.org/stdlib/testing/require"
)

type testConfig struct {
	Addr string
}

type testLocker interface {
	Lock()
}

func find(t *testing.T, name string) starter.Descriptor {
	t.Helper()
	for _, d := range starter.Descriptors() {
		if d.Name == name {
			return d
		}
	}
	t.Fatalf("component %q not registered", name)
	return starter.Descriptor{}
}

func TestComponent(t *testing.T) {
	starter.Component("lock-redis-test",
		starter.Kind("lock"),
		starter.Claims("${spring.lock}", "redis"),
		starter.Config[testConfig](),
	)

	c := find(t, "lock-redis-test")
	require.String(t, c.Name).Equal("lock-redis-test")
	require.String(t, c.Kind).Equal("lock")
	require.Slice(t, c.Claims).Equal([]starter.Claim{
		{Prefix: "${spring.lock}", Backend: "redis"},
	})
	require.Slice(t, c.Configs).Equal([]reflect.Type{reflect.TypeFor[testConfig]()})
	require.That(t, c.Schema).Nil()
}

// A component may claim several prefixes and bind several configs (kafka binds
// a publisher and a consumer under different prefixes).
func TestComponentAccumulates(t *testing.T) {
	starter.Component("kafka-test",
		starter.Kind("messaging"),
		starter.Claims("${spring.messaging.publisher}", "kafka"),
		starter.Claims("${spring.messaging.consumer}", "kafka"),
		starter.Config[testConfig](),
		starter.Config[testLocker](),
	)

	c := find(t, "kafka-test")
	require.Slice(t, c.Claims).Equal([]starter.Claim{
		{Prefix: "${spring.messaging.publisher}", Backend: "kafka"},
		{Prefix: "${spring.messaging.consumer}", Backend: "kafka"},
	})
	require.Number(t, len(c.Configs)).Equal(2)
}

// A concrete-component prefix carries no backend.
func TestComponentConcretePrefix(t *testing.T) {
	starter.Component("widget-store-test",
		starter.Kind("widget"),
		starter.Claims("${spring.widget.store}", ""),
		starter.Config[testConfig](),
	)

	c := find(t, "widget-store-test")
	require.Slice(t, c.Claims).Equal([]starter.Claim{
		{Prefix: "${spring.widget.store}", Backend: ""},
	})
}

// A mechanism component binds no struct and declares its shape instead.
func TestComponentMechanism(t *testing.T) {
	starter.Component("config-file-test",
		starter.Kind("config"),
		starter.ConfigSchema(&starter.Schema{
			Type:        "object",
			Description: "no bound prefix",
		}),
	)

	c := find(t, "config-file-test")
	require.That(t, c.Schema).NotNil()
	require.String(t, c.Schema.Type).Equal("object")
	require.Slice(t, c.Configs).Nil()
}

func TestComponentPanics(t *testing.T) {
	cases := []struct {
		name string
		expr string
		fn   func()
	}{
		{"empty name", "component name cannot be empty", func() {
			starter.Component("")
		}},
		{"empty kind", "kind cannot be empty", func() {
			starter.Component("x", starter.Kind(""))
		}},
		{"kind twice", "kind declared twice", func() {
			starter.Component("x", starter.Kind("a"), starter.Kind("b"))
		}},
		{"empty claim prefix", "claim prefix cannot be empty", func() {
			starter.Component("x", starter.Claims("", "redis"))
		}},
		{"nil schema", "schema is nil", func() {
			starter.Component("x", starter.ConfigSchema(nil))
		}},
		{"schema twice", "schema declared twice", func() {
			s := &starter.Schema{Type: "object"}
			starter.Component("x", starter.ConfigSchema(s), starter.ConfigSchema(s))
		}},
		{"duplicate name", "component dup-name-test registered twice", func() {
			starter.Component("dup-name-test", starter.Kind("x"))
			starter.Component("dup-name-test", starter.Kind("y"))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Panic(t, c.fn, c.expr)
		})
	}
}

func TestDescriptorsSorted(t *testing.T) {
	starter.Component("descriptors-b-test", starter.Kind("b"))
	starter.Component("descriptors-a-test", starter.Kind("a"))

	got := starter.Descriptors()
	idxA, idxB := -1, -1
	for i, c := range got {
		switch c.Name {
		case "descriptors-a-test":
			idxA = i
		case "descriptors-b-test":
			idxB = i
		}
	}
	require.That(t, idxA >= 0).True()
	require.That(t, idxB >= 0).True()
	require.That(t, idxA < idxB).True()
}

// Descriptors returns a snapshot: replacing an element of the returned slice
// does not touch the registry.
func TestDescriptorsReturnsCopy(t *testing.T) {
	starter.Component("descriptors-copy-test", starter.Kind("x"))

	first := starter.Descriptors()
	for i := range first {
		if first[i].Name == "descriptors-copy-test" {
			first[i] = starter.Descriptor{Name: "mutated"}
		}
	}

	second := find(t, "descriptors-copy-test")
	require.String(t, second.Name).Equal("descriptors-copy-test")
}
