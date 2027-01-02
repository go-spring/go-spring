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

package StarterIoTDB

import (
	"context"
	"testing"

	"github.com/apache/iotdb-client-go/v2/client"
	"go-spring.org/cloud/discovery"
	"go-spring.org/cloud/governance/dataplane/outbound"
)

func TestNewTableClientRejectsNilPool(t *testing.T) {
	if _, err := NewTableClient(nil, validConfig(), nil); err == nil {
		t.Fatal("NewTableClient(nil) returned nil error")
	}
}

func TestNewTreeClientRejectsNilPool(t *testing.T) {
	if _, err := NewTreeClient(nil, validConfig(), nil); err == nil {
		t.Fatal("NewTreeClient(nil) returned nil error")
	}
}

func TestNewClientsRequireRuntime(t *testing.T) {
	if _, err := NewTableClient(&client.TableSessionPool{}, validConfig(), nil); err == nil {
		t.Fatal("NewTableClient accepted a nil runtime")
	}
	if _, err := NewTreeClient(&client.SessionPool{}, validConfig(), nil); err == nil {
		t.Fatal("NewTreeClient accepted a nil runtime")
	}
}

func TestConfigValidateRejectsInvalidConfig(t *testing.T) {
	c := validConfig()
	c.Host = ""
	if err := c.Validate(); err == nil {
		t.Fatal("Config.Validate accepted a config with no address")
	}
}

func TestDefaultDriverMeshModeRequiresFixedAddress(t *testing.T) {
	t.Setenv("GS_MESH_MODE", "on")
	c := validConfig()
	c.Host = ""
	c.ServiceName = "iotdb-cluster"
	c.Discovery = "static"
	if _, err := (DefaultDriver{}).CreateClient(context.Background(), "x", c, &outbound.Runtime{}); err == nil {
		t.Fatal("DefaultDriver.CreateClient accepted a service-name-only entry in mesh mode")
	}
}

func TestResolveAddresses(t *testing.T) {
	mgr := discovery.NewManager(map[string]discovery.Discovery{
		"static": discovery.NewStaticDiscovery(
			discovery.Endpoint{Addr: "10.0.0.1:6667", Healthy: true},
			discovery.Endpoint{Addr: "10.0.0.2:6667", Healthy: true},
			discovery.Endpoint{Addr: "10.0.0.3:6667", Disabled: true},
		),
	})
	rt := &outbound.Runtime{Directory: mgr}

	addrs, err := resolveAddresses(context.Background(), Config{
		Addressing: discovery.Addressing{ServiceName: "iotdb-cluster", Discovery: "static"},
	}, rt)
	if err != nil {
		t.Fatalf("resolveAddresses returned error: %v", err)
	}
	if len(addrs) != 2 || addrs[0] != "10.0.0.1:6667" || addrs[1] != "10.0.0.2:6667" {
		t.Fatalf("addresses=%v", addrs)
	}

	for _, c := range []Config{
		{Addressing: discovery.Addressing{ServiceName: "iotdb-cluster"}},
		{Addressing: discovery.Addressing{ServiceName: "iotdb-cluster", Discovery: "missing"}},
	} {
		if _, err := resolveAddresses(context.Background(), c, rt); err == nil {
			t.Fatalf("resolveAddresses(%+v) returned nil error", c.Addressing)
		}
	}

	disabledOnly := &outbound.Runtime{Directory: discovery.NewManager(map[string]discovery.Discovery{
		"static": discovery.NewStaticDiscovery(
			discovery.Endpoint{Addr: "10.0.0.1:6667", Disabled: true},
		),
	})}
	if _, err := resolveAddresses(context.Background(), Config{
		Addressing: discovery.Addressing{ServiceName: "iotdb-cluster", Discovery: "static"},
	}, disabledOnly); err == nil {
		t.Fatal("resolveAddresses accepted a discovery snapshot with only disabled endpoints")
	}
}

func TestResolveAddressesPrefersHealthySeeds(t *testing.T) {
	mgr := discovery.NewManager(map[string]discovery.Discovery{
		"static": discovery.NewStaticDiscovery(
			discovery.Endpoint{Addr: "10.0.0.1:6667"},
			discovery.Endpoint{Addr: "10.0.0.2:6667", Healthy: true, Weight: 0},
			discovery.Endpoint{Addr: "10.0.0.3:6667", Healthy: true, Weight: 1},
			discovery.Endpoint{Addr: "10.0.0.4:6667", Healthy: true, Weight: 1, Disabled: true},
		),
	})
	rt := &outbound.Runtime{Directory: mgr}
	addrs, err := resolveAddresses(context.Background(), Config{
		Addressing: discovery.Addressing{ServiceName: "iotdb-cluster", Discovery: "static"},
	}, rt)
	if err != nil {
		t.Fatalf("resolveAddresses returned error: %v", err)
	}
	want := []string{"10.0.0.3:6667", "10.0.0.2:6667"}
	if len(addrs) != len(want) || addrs[0] != want[0] || addrs[1] != want[1] {
		t.Fatalf("addresses=%v, want %v", addrs, want)
	}

	unhealthyOnly := &outbound.Runtime{Directory: discovery.NewManager(map[string]discovery.Discovery{
		"static": discovery.NewStaticDiscovery(
			discovery.Endpoint{Addr: "10.0.0.1:6667"},
			discovery.Endpoint{Addr: "10.0.0.2:6667", Weight: 1},
			discovery.Endpoint{Addr: "10.0.0.3:6667", Disabled: true, Weight: 1},
		),
	})}
	addrs, err = resolveAddresses(context.Background(), Config{
		Addressing: discovery.Addressing{ServiceName: "iotdb-cluster", Discovery: "static"},
	}, unhealthyOnly)
	if err != nil {
		t.Fatalf("resolveAddresses returned error: %v", err)
	}
	want = []string{"10.0.0.2:6667", "10.0.0.1:6667"}
	if len(addrs) != len(want) || addrs[0] != want[0] || addrs[1] != want[1] {
		t.Fatalf("addresses=%v, want %v", addrs, want)
	}
}
