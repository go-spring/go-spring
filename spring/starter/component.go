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

// Package starter declares a starter's component metadata in one place.
//
// A starter calls [Component] once from its own init() in starter.go:
//
//	func init() {
//	    starter.Component("lock-redis",
//	        starter.Kind("lock"),
//	        starter.Claims("${spring.lock}", "redis"),
//	        starter.Config[Config](),
//	    )
//	}
//
// Declaration and registration are one call on purpose: the declaration belongs
// in starter.go (see starter/DESIGN.md), and a component exists only once the
// process catalog knows about it. The prior two-step form (a package-level
// Component variable plus Register) left a silent failure mode: a starter could
// declare without registering.
//
// The declaration has two consumers:
//
//   - The gs-schema generator reads it statically (AST, never executing the
//     package) to derive schema.json and to check the configuration naming
//     rules. It joins the declaration with the conf.BindByBackend /
//     conf.BindEach call in the same package; the two must agree.
//   - The actuator reads it at runtime through [Descriptors] to answer "which
//     components does this process declare, and what does each own".
//
// Every field answers at least two real questions:
//
//	Name     — registry key, actuator entry, documentation heading.
//	Kind     — config family root; every claim lives under spring.<Kind>.
//	Claims   — configuration prefixes the component owns; the backend names
//	           the implementation for a capability prefix, and is empty for a
//	           concrete-component prefix.
//	Configs  — config struct types, for schema generation and for the
//	           actuator to report what the component is configured by.
//	Schema   — config shape of a mechanism component that binds no struct;
//	           the escape hatch that puts such a starter in the catalog even
//	           when its schema.json has to stay hand-written.
//
// A descriptor is immutable once registered: [Descriptors] returns a snapshot
// copy but shares the slices inside each Descriptor.
package starter

import (
	"reflect"
	"sort"
	"sync"
)

// Descriptor is a starter's self-description. Build one with [Component]; a
// mechanism component that binds no config struct may also set Schema through
// [ConfigSchema].
type Descriptor struct {
	// Name is the component identity, e.g. "lock-redis". It is the registry
	// key and must be unique in a process.
	Name string

	// Kind is the configuration family root the component belongs to, e.g.
	// "lock". Every claim prefix must be "spring.<Kind>" or a descendant of it:
	// lock-redis is Kind("lock") with prefix spring.lock, gorm-mysql is
	// Kind("gorm") with prefix spring.gorm (backend mysql).
	Kind string

	// Claims lists the configuration prefixes this component owns. A claim
	// with a non-empty Backend is a capability prefix (spring.lock.<name>
	// with backend=redis); an empty Backend is a concrete-component prefix
	// (spring.kafka.<name>).
	Claims []Claim

	// Configs are the config struct types the component binds. A component
	// may bind more than one (kafka binds a publisher and a consumer config).
	Configs []reflect.Type

	// Schema is the configuration shape of a mechanism component that has no
	// bound config struct. It is nil for struct-bound components, whose shape
	// is derived from Configs.
	Schema *Schema
}

// Claim names one configuration prefix and, for a capability prefix, the
// backend value that selects this component.
type Claim struct {
	// Prefix is the configuration prefix with its leading "${", e.g.
	// "${spring.lock}".
	Prefix string

	// Backend is the value of the entry's backend field that this component
	// claims. Empty means the prefix itself names the implementation, so no
	// backend field participates.
	Backend string
}

// Schema is the JSON Schema subset a mechanism component uses to declare its
// configuration shape. It mirrors the node the gs-schema generator emits, so
// the declaration remains the single source of the hand-written schema.json
// it replaces.
type Schema struct {
	// Title is the node's title, rendered as the schema's title. Mechanism
	// components use it to name the configuration they describe (a prefix-less
	// provider has no prefix to derive it from).
	Title string `json:"title,omitempty"`

	// Type is the JSON type: "object", "string", "integer", "number",
	// "boolean", or "array".
	Type string `json:"type,omitempty"`

	// Description is free-form prose rendered as the node's description.
	Description string `json:"description,omitempty"`

	// Default is the node's default value; nil means no default.
	Default any `json:"default,omitempty"`

	// Const pins the node to a single value, e.g. a backend name.
	Const any `json:"const,omitempty"`

	// Properties are the child nodes of an object, keyed by property name.
	Properties map[string]*Schema `json:"properties,omitempty"`

	// Required lists the property names that must be present.
	Required []string `json:"required,omitempty"`
}

// Option mutates a Descriptor while [Component] builds it.
type Option func(*Descriptor)

// Kind declares the component's capability family.
func Kind(kind string) Option {
	return func(c *Descriptor) {
		if kind == "" {
			panic("starter: component " + c.Name + ": kind cannot be empty")
		}
		if c.Kind != "" {
			panic("starter: component " + c.Name + ": kind declared twice")
		}
		c.Kind = kind
	}
}

// Claims declares one configuration prefix the component owns. Call it once
// per prefix; backend is empty for a concrete-component prefix.
func Claims(prefix, backend string) Option {
	return func(c *Descriptor) {
		if prefix == "" {
			panic("starter: component " + c.Name + ": claim prefix cannot be empty")
		}
		c.Claims = append(c.Claims, Claim{Prefix: prefix, Backend: backend})
	}
}

// Config declares a config struct type the component binds. Call it once per
// bound struct.
func Config[T any]() Option {
	t := reflect.TypeFor[T]()
	return func(c *Descriptor) {
		c.Configs = append(c.Configs, t)
	}
}

// ConfigSchema declares the configuration shape of a mechanism component that
// binds no config struct. Exactly one such schema may be declared.
func ConfigSchema(s *Schema) Option {
	return func(c *Descriptor) {
		if s == nil {
			panic("starter: component " + c.Name + ": schema is nil")
		}
		if c.Schema != nil {
			panic("starter: component " + c.Name + ": schema declared twice")
		}
		c.Schema = s
	}
}

// Component declares the starter's component and registers it in the process
// catalog. Call it once from the starter's init() in starter.go.
//
// It panics on an empty name, on option errors, and when the name is already
// registered: all three are declaration errors, so they fail at package
// initialization rather than at first use.
func Component(name string, opts ...Option) {
	if name == "" {
		panic("starter: component name cannot be empty")
	}
	c := Descriptor{Name: name}
	for _, opt := range opts {
		opt(&c)
	}
	mu.Lock()
	defer mu.Unlock()
	if _, ok := byName[c.Name]; ok {
		panic("starter: component " + c.Name + " registered twice")
	}
	byName[c.Name] = c
}

var (
	mu     sync.RWMutex
	byName = map[string]Descriptor{}
)

// Descriptors returns the registered descriptors sorted by name. The returned
// slice is a copy; the Descriptor values inside are the registered ones.
func Descriptors() []Descriptor {
	mu.RLock()
	out := make([]Descriptor, 0, len(byName))
	for _, c := range byName {
		out = append(out, c)
	}
	mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
