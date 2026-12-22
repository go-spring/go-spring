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
	assert.Error(t, err).Matches("no bean")
}

func TestValidate_MissingConstructorDependency(t *testing.T) {
	err := Configure(func(app App) {
		app.Provide(func(dep *validateDep) *struct{ Dep *validateDep } {
			return &struct{ Dep *validateDep }{Dep: dep}
		})
	}).Validate()
	assert.Error(t, err).NotNil()
	assert.Error(t, err).Matches("no bean")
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

type validateProfileDep struct {
	Addr string `value:"${validate.addr}"`
	N    int    `value:"${validate.n}"`
}

type validateProfileConsumer struct {
	Dep *validateProfileDep `autowire:""`
}

func TestValidate_DescribeWhyBeanIsMissing(t *testing.T) {
	// A profile-gated bean reads as its profiles, with the property it reads.
	err := Configure(func(app App) {
		app.Provide(&validateProfileDep{}).OnProfiles("dev")
		app.Provide(&validateProfileConsumer{})
	}).Validate()
	assert.Error(t, err).Matches(`the bean validateProfileDep\(\S*\) of type \*gs.validateProfileDep is registered but disabled by condition OnProfiles\(dev\), property "spring.profiles.active" is unset; satisfy the condition`)
}

func TestValidate_DescribeConfigBindingFailure(t *testing.T) {
	// An unset property names the field and says how to fix it.
	err := Configure(func(app App) {
		app.Provide(&validateProfileDep{})
		app.Provide(&validateProfileConsumer{})
	}).Validate()
	assert.Error(t, err).Matches(`cannot wire bean validateProfileDep\(\S*\): field Addr: property "validate.addr" is not set; set it in the configuration, or give its tag a default like \$\{validate.addr:=\.\.\.\}`)

	// A value of the wrong type shows the value and the expected type.
	err = Configure(func(app App) {
		app.Property("validate.addr", "a")
		app.Property("validate.n", "abc")
		app.Provide(&validateProfileDep{})
		app.Provide(&validateProfileConsumer{})
	}).Validate()
	assert.Error(t, err).Matches(`field N: property "validate.n" is "abc", which is not a valid int`)
}
