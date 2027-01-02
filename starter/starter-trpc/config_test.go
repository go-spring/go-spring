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
package StarterTRPC

import (
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestBindConf: an explicitly empty conf is refused at bind. tRPC-Go reads the
// file from the path as given, so an empty path would only fail later, inside
// LoadConfig, as "open : no such file".
func TestBindConf(t *testing.T) {
	var bad Config
	assert.Error(t, conf.Bind(flatten.MapProperties(map[string]any{"conf": ""}), &bad)).Matches("conf")

	var c Config
	assert.That(t, conf.Bind(flatten.NewProperties(map[string]string{}), &c)).Nil()
	assert.String(t, c.Conf).Equal("trpc_go.yaml")
}
