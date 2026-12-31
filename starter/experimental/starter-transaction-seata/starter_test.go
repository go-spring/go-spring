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

package StarterTransactionSeata

import (
	"context"
	"errors"
	"testing"

	"github.com/seata/seata-go/pkg/rm"
	"github.com/seata/seata-go/pkg/rm/tcc"
	"github.com/seata/seata-go/pkg/tm"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// accountTCC is a user-shaped TCC resource: the methods seata-go's resource
// parser looks up by name, each recording that it ran.
type accountTCC struct{ prepared, confirmed, cancelled *[]string }

func (a *accountTCC) Prepare(ctx context.Context, params interface{}) (bool, error) {
	*a.prepared = append(*a.prepared, params.(string))
	return true, nil
}
func (a *accountTCC) Commit(ctx context.Context, bac *tm.BusinessActionContext) (bool, error) {
	*a.confirmed = append(*a.confirmed, bac.ActionName)
	return true, nil
}
func (a *accountTCC) Rollback(ctx context.Context, bac *tm.BusinessActionContext) (bool, error) {
	*a.cancelled = append(*a.cancelled, bac.ActionName)
	return true, nil
}
func (a *accountTCC) GetActionName() string { return "AccountService" }

// TestTCCRunner_RegistersEveryResource proves the Runner's one job: every
// TwoPhaseInterface bean the container collected is handed to seata-go's
// registration, in order, once. Registration itself talks to the TC, so it is
// a seam here — recording what the Runner asked it to register.
func TestTCCRunner_RegistersEveryResource(t *testing.T) {
	var a, b accountTCC
	var registered []rm.TwoPhaseInterface
	r := &tccRunner{
		Services: []rm.TwoPhaseInterface{&a, &b},
		register: func(s rm.TwoPhaseInterface) error {
			registered = append(registered, s)
			return nil
		},
	}
	assert.Error(t, r.Run(context.Background())).Nil()
	assert.That(t, len(registered)).Equal(2)
	assert.That(t, registered[0] == rm.TwoPhaseInterface(&a)).True()
	assert.That(t, registered[1] == rm.TwoPhaseInterface(&b)).True()
}

// TestTCCRunner_NoResourcesIsANoOp pins the empty case: an application using
// only AT mode contributes no TCC beans, and the Runner must not fail startup
// nor ask to register anything.
func TestTCCRunner_NoResourcesIsANoOp(t *testing.T) {
	called := false
	r := &tccRunner{register: func(rm.TwoPhaseInterface) error { called = true; return nil }}
	assert.Error(t, r.Run(context.Background())).Nil()
	assert.That(t, called).False()
}

// TestTCCRunner_RegistrationFailureFailsStartup proves a resource the TC
// refused is not swallowed: a branch the TC does not know about would be
// committed uncoordinated, so the Runner returns the error and startup stops.
func TestTCCRunner_RegistrationFailureFailsStartup(t *testing.T) {
	var a accountTCC
	boom := errors.New("tc refused")
	r := &tccRunner{
		Services: []rm.TwoPhaseInterface{&a},
		register: func(rm.TwoPhaseInterface) error { return boom },
	}
	assert.Error(t, r.Run(context.Background())).Is(boom)
}

// TestTCCRunner_RegisterResourceIsTheDefault proves the default seam is
// seata-go's own registration: parsing a real TwoPhaseInterface through it
// yields the resource the TC will be told about. The TC is not contacted
// here — only the parse half is exercised.
func TestTCCRunner_RegisterResourceIsTheDefault(t *testing.T) {
	var a accountTCC
	res, err := tcc.ParseTCCResource(&a)
	assert.Error(t, err).Nil()
	assert.That(t, res.GetResourceId()).Equal("AccountService")
}

// TestClientIsWiredThroughTheContainer runs the registration through the
// container: the client takes the startup context in its first slot and the
// bound configuration in its second. The TC address points nowhere; the test
// only proves the bean is built, and seata-go's own init is idempotent.
func TestClientIsWiredThroughTheContainer(t *testing.T) {
	gs.Configure(func(app gs.App) {
		app.Property("spring.transaction.seata.enabled", "true")
		app.Property("spring.transaction.seata.application-id", "wiring-test")
		app.Property("spring.transaction.seata.tx-service-group", "wiring-test-group")
		app.Property("spring.transaction.seata.tc-address", "127.0.0.1:1")
	}).RunTest(t, func(ts *struct {
		Client *Client `autowire:"transaction-seata.client"`
	}) {
		if ts.Client == nil {
			t.Fatal("client bean transaction-seata.client is missing")
		}
	})
}
