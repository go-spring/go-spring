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

package StarterGRPCClient

import (
	"context"
	"strings"
	"testing"

	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/outbound"
	clientfault "go-spring.org/cloud/governance/dataplane/outbound/fault"
	"go-spring.org/cloud/governance/dataplane/outbound/resilience"
	"go-spring.org/cloud/traffic"
	"go-spring.org/stdlib/testing/assert"
)

func newTestRuntime(t *testing.T, disc *discovery.Manager) *outbound.Runtime {
	t.Helper()
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	res, err := resilience.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	return &outbound.Runtime{
		Resilience:  res,
		LoadBalance: mustLbManager(t),
		ClientFault: clientfault.NewManager(),
		Traffic:     traffic.NewDefaultPropagator(traffic.DefaultBinding()),
		Directory:   disc,
	}
}

func TestConfigValidateRequiresAddrOrServiceName(t *testing.T) {
	assert.That(t, Config{}.Validate() != nil).True()
	assert.That(t, Config{Addr: "127.0.0.1:1"}.Validate()).Nil()
	assert.That(t, Config{Addressing: discovery.Addressing{ServiceName: "echo", Discovery: "default"}}.Validate()).Nil()
}

// TestEntryChainRegisteredAtConstructionAndReleasedOnClose pins the phase
// contract fix: the chain is registered when the entry is built, a second entry
// on the same service label fails at construction instead of at some later
// Dial, and Close releases the label so a later entry can register it again.
func TestEntryChainRegisteredAtConstructionAndReleasedOnClose(t *testing.T) {
	disc := discovery.NewManager(map[string]discovery.Discovery{
		"default": discovery.NewStaticDiscovery(discovery.Endpoint{Addr: "127.0.0.1:1", Healthy: true}),
	})
	rt := newTestRuntime(t, disc)
	cfg := Config{Addressing: discovery.Addressing{ServiceName: "echo", Discovery: "default"}}

	first, err := DefaultDriver{}.CreateClient(context.Background(), "echo-a", cfg, rt)
	assert.That(t, err).Nil()

	_, err = DefaultDriver{}.CreateClient(context.Background(), "echo-b", cfg, rt)
	assert.That(t, err).NotNil()
	assert.That(t, strings.Contains(err.Error(), "already has a chain")).True()

	assert.That(t, first.Close()).Nil()
	again, err := DefaultDriver{}.CreateClient(context.Background(), "echo-c", cfg, rt)
	assert.That(t, err).Nil()
	assert.That(t, again.Close()).Nil()
}

// TestDiscoveryNeedsBackendAndFixedAddressDoesNotChain pins the two addressing
// failures at construction and that a fixed-address entry registers no chain.
func TestDiscoveryNeedsBackendAndFixedAddressDoesNotChain(t *testing.T) {
	rt := newTestRuntime(t, discovery.NewManager(map[string]discovery.Discovery{}))

	_, err := DefaultDriver{}.CreateClient(context.Background(), "no-backend",
		Config{Addressing: discovery.Addressing{ServiceName: "echo"}}, rt)
	assert.That(t, err).NotNil()

	_, err = DefaultDriver{}.CreateClient(context.Background(), "missing",
		Config{Addressing: discovery.Addressing{ServiceName: "echo", Discovery: "nope"}}, rt)
	assert.That(t, err).NotNil()

	c, err := DefaultDriver{}.CreateClient(context.Background(), "fixed", Config{Addr: "127.0.0.1:1"}, rt)
	assert.That(t, err).Nil()
	assert.That(t, c.Close()).Nil()
}
