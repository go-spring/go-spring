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

package StarterAnts

import (
	"testing"
	"time"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
)

func TestConfigDefaults(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.NewProperties(map[string]string{
		"spring.ants.main.size": "256",
	}))
	var got Config
	err := conf.BindEach(p, "${spring.ants}", func(name string, c Config) error {
		if name != "main" {
			t.Fatalf("unexpected name %q", name)
		}
		got = c
		return nil
	})
	if err != nil {
		t.Fatalf("BindEach: %v", err)
	}
	if got.Driver != "?" {
		t.Fatalf("Driver = %q, want \"?\"", got.Driver)
	}
	if got.Size != 256 {
		t.Fatalf("Size = %d, want 256", got.Size)
	}
	if got.ExpiryDuration != time.Second {
		t.Fatalf("ExpiryDuration = %v, want 1s", got.ExpiryDuration)
	}
	if got.PreAlloc || got.Nonblocking || got.DisablePurge {
		t.Fatalf("unexpected bool defaults: %+v", got)
	}
	if got.MaxBlockingTasks != 0 {
		t.Fatalf("MaxBlockingTasks = %d, want 0", got.MaxBlockingTasks)
	}
	if got.ReleaseTimeout != 0 {
		t.Fatalf("ReleaseTimeout = %v, want 0s", got.ReleaseTimeout)
	}
}

func TestConfigExplicitBinding(t *testing.T) {
	p := flatten.NewPropertiesStorage(flatten.NewProperties(map[string]string{
		"spring.ants.io.driver":             "corp",
		"spring.ants.io.size":               "16",
		"spring.ants.io.expiry-duration":    "5s",
		"spring.ants.io.pre-alloc":          "true",
		"spring.ants.io.max-blocking-tasks": "32",
		"spring.ants.io.nonblocking":        "true",
		"spring.ants.io.disable-purge":      "true",
		"spring.ants.io.release-timeout":    "3s",
	}))
	var got Config
	if err := conf.BindEach(p, "${spring.ants}", func(_ string, c Config) error {
		got = c
		return nil
	}); err != nil {
		t.Fatalf("BindEach: %v", err)
	}
	want := Config{
		Driver:           "corp",
		Size:             16,
		ExpiryDuration:   5 * time.Second,
		PreAlloc:         true,
		MaxBlockingTasks: 32,
		Nonblocking:      true,
		DisablePurge:     true,
		ReleaseTimeout:   3 * time.Second,
	}
	if got != want {
		t.Fatalf("bound config = %+v, want %+v", got, want)
	}
}

func TestConfigValidation(t *testing.T) {
	cases := []struct {
		name  string
		props map[string]string
	}{
		{
			name: "negative expiry-duration",
			props: map[string]string{
				"spring.ants.bad.expiry-duration": "-1s",
			},
		},
		{
			name: "negative max-blocking-tasks",
			props: map[string]string{
				"spring.ants.bad.max-blocking-tasks": "-1",
			},
		},
		{
			name: "negative release-timeout",
			props: map[string]string{
				"spring.ants.bad.release-timeout": "-500ms",
			},
		},
		{
			name: "pre-alloc with zero size",
			props: map[string]string{
				"spring.ants.bad.size":      "0",
				"spring.ants.bad.pre-alloc": "true",
			},
		},
		{
			name: "pre-alloc with negative size",
			props: map[string]string{
				"spring.ants.bad.size":      "-4",
				"spring.ants.bad.pre-alloc": "true",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := flatten.NewPropertiesStorage(flatten.NewProperties(tc.props))
			err := conf.BindEach(p, "${spring.ants}", func(_ string, _ Config) error {
				return nil
			})
			if err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}
