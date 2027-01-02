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

package StarterDiscoveryK8s

import (
	"testing"
	"time"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestBindRefreshInterval: refresh-interval must be positive. It used to fall
// back to 10s in the dns watcher when configured as 0 or a negative value, a
// second copy of the default that binding now makes unreachable.
func TestBindRefreshInterval(t *testing.T) {
	for _, bad := range []string{"0", "-1s"} {
		var c Config
		p := flatten.MapProperties(map[string]any{"refresh-interval": bad})
		assert.Error(t, conf.Bind(p, &c)).Matches("Config.RefreshInterval")
	}

	var c Config
	err := conf.Bind(flatten.NewProperties(map[string]string{"port": "6379"}), &c)
	if err != nil {
		t.Fatal(err)
	}
	assert.Number(t, c.RefreshInterval).Equal(10 * time.Second)
}
