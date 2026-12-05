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

package gs

import (
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

type validateDep struct{}

type validateConsumer struct {
	Dep *validateDep `autowire:""`
}

func TestValidate_ValidGraph(t *testing.T) {
	err := Configure(func(app App) {
		app.Provide(&validateDep{})
		app.Provide(&validateConsumer{})
	}).Validate()
	assert.Error(t, err).Nil()
}

func TestValidate_MissingFieldDependency(t *testing.T) {
	err := Configure(func(app App) {
		app.Provide(&validateConsumer{})
	}).Validate()
	assert.Error(t, err).NotNil()
	assert.Error(t, err).Matches("cannot find bean")
}

func TestValidate_MissingConstructorDependency(t *testing.T) {
	err := Configure(func(app App) {
		app.Provide(func(dep *validateDep) *struct{ Dep *validateDep } {
			return &struct{ Dep *validateDep }{Dep: dep}
		})
	}).Validate()
	assert.Error(t, err).NotNil()
	assert.Error(t, err).Matches("cannot find bean")
}

type validateCycleA struct{}

type validateCycleB struct{}

func TestValidate_CircularDependency(t *testing.T) {
	err := Configure(func(app App) {
		app.Provide(func(_ *validateCycleB) *validateCycleA { return &validateCycleA{} })
		app.Provide(func(_ *validateCycleA) *validateCycleB { return &validateCycleB{} })
	}).Validate()
	assert.Error(t, err).NotNil()
	assert.Error(t, err).Matches("circular autowire dependency")
}

// TestValidate_DoesNotConstruct pins the core promise: constructors do not run.
func TestValidate_DoesNotConstruct(t *testing.T) {
	constructed := false
	err := Configure(func(app App) {
		app.Provide(func() *validateDep {
			constructed = true
			return &validateDep{}
		})
	}).Validate()
	assert.Error(t, err).Nil()
	assert.That(t, constructed).False()
}
