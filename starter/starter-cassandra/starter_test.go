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

package StarterCassandra

import (
	"testing"

	"go-spring.org/cloud/discovery"
	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// bindInstances binds the entries the way starter.go does.
func bindInstances(data map[string]string) (map[string]Config, error) {
	p := flatten.NewPropertiesStorage(flatten.NewProperties(data))
	m := make(map[string]Config)
	err := conf.BindEach(p, "${spring.cassandra}", func(name string, c Config) error {
		m[name] = c
		return nil
	})
	return m, err
}

// TestInstancesBind pins the key shape: each entry lives directly under
// spring.cassandra.<name>, with no backend discriminator.
func TestInstancesBind(t *testing.T) {
	m, err := bindInstances(map[string]string{
		"spring.cassandra.main.keyspace":    "ks",
		"spring.cassandra.main.hosts[0]":    "10.0.0.1",
		"spring.cassandra.main.cql-version": "3.4.0",
		"spring.cassandra.main.consistency": "one",
	})
	assert.Error(t, err).Nil()

	c := m["main"]
	assert.That(t, c.Keyspace).Equal("ks")
	assert.That(t, c.CQLVersion).Equal("3.4.0")
	assert.That(t, c.Consistency).Equal("one")
	assert.That(t, c.Hosts).Equal([]string{"10.0.0.1"})
}

// TestContactTarget pins the diagnostic wording: discovery-routed entries name
// the service (hosts is a leftover there), direct entries name the hosts.
func TestContactTarget(t *testing.T) {
	assert.String(t, contactTarget(Config{Hosts: []string{"a:9042", "b:9042"}})).Equal("cluster a:9042,b:9042")
	assert.String(t, contactTarget(Config{Addressing: discovery.Addressing{ServiceName: "cassandra"}, Hosts: []string{"leftover"}})).Equal("service cassandra")
}
