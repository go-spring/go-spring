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

package StarterGoZero

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zeromicro/go-zero/core/service"
	"go-spring.org/stdlib/testing/assert"
)

func TestNewServiceConfAndApply(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "service.yaml")
	err := os.WriteFile(path, []byte("Name: shared\nMode: dev\nLog:\n  Encoding: plain\n"), 0o600)
	assert.That(t, err).Nil()

	shared, err := NewServiceConf(Config{ConfigFile: path})
	assert.That(t, err).Nil()
	assert.String(t, shared.Name).Equal("shared")
	assert.String(t, shared.Mode).Equal("dev")
	assert.String(t, shared.Log.Encoding).Equal("plain")

	// Preserves protocol-specific Name while applying shared process-wide fields.
	dst := service.ServiceConf{Name: "greet-api", Mode: "pro"}
	ApplyServiceConf(&dst, shared)
	assert.String(t, dst.Name).Equal("greet-api")
	assert.String(t, dst.Mode).Equal("dev")
	assert.String(t, dst.Log.Encoding).Equal("plain")

	// Empty dst.Name falls back to shared.Name.
	empty := service.ServiceConf{}
	ApplyServiceConf(&empty, shared)
	assert.String(t, empty.Name).Equal("shared")
}
