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
package StarterS3

import (
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestBindEndpoint: minio reads the endpoint as "<scheme>://<endpoint>" and
// refuses a path or an empty host at construction. Binding refuses those now;
// every host shape minio accepts still binds.
func TestBindEndpoint(t *testing.T) {
	for _, bad := range []string{"127.0.0.1:9000/buckets", "http://127.0.0.1:9000", ":9000", "127.0.0.1:9000 x"} {
		var c Config
		p := flatten.MapProperties(map[string]any{"endpoint": bad, "access-key-id": "k", "secret-access-key": "s"})
		assert.Error(t, conf.Bind(p, &c)).Matches("endpoint")
	}
	for _, ok := range []string{"127.0.0.1:9000", "s3.amazonaws.com", "s3.amazonaws.com:443", "[::1]:9000", "localhost:9000/"} {
		var c Config
		p := flatten.MapProperties(map[string]any{"endpoint": ok, "access-key-id": "k", "secret-access-key": "s"})
		assert.That(t, conf.Bind(p, &c)).Nil()
	}
}
