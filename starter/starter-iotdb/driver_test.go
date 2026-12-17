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

func TestDefaultDriverRejectsInvalidConfig(t *testing.T) {
	c := validConfig()
	c.Host = ""
	if _, err := (DefaultDriver{}).CreateClient(context.Background(), "x", c, nil); err == nil {
		t.Fatal("DefaultDriver.CreateClient accepted a config with no address")
	}
}

func TestDefaultDriverRejectsUnknownModel(t *testing.T) {
	c := validConfig()
	c.Model = "graph"
	if _, err := (DefaultDriver{}).CreateClient(context.Background(), "x", c, nil); err == nil {
		t.Fatal("DefaultDriver.CreateClient accepted an unknown model")
	}
}
