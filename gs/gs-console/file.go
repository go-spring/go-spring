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

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/stdlib/errutil"
)

// filePublisher reads and atomically writes local rule files consumed by
// source.FileSource.
type filePublisher struct{}

func (filePublisher) Get(_ context.Context, root string, cfg BackendConfig) (ReadResult, error) {
	cfg.Kind = "file"
	path, err := cfg.ResolveAddress(root)
	if err != nil {
		return ReadResult{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ReadResult{Address: path, Found: false}, nil
		}
		return ReadResult{}, errutil.Explain(err, "file backend: read %s failed", path)
	}
	return ReadResult{
		Address: path,
		Found:   true,
		Content: string(data),
		Version: source.ContentVersion(data),
	}, nil
}

func (filePublisher) Put(_ context.Context, root string, cfg BackendConfig, content []byte) (PublishResult, error) {
	cfg.Kind = "file"
	path, err := cfg.ResolveAddress(root)
	if err != nil {
		return PublishResult{}, err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return PublishResult{}, errutil.Explain(err, "file backend: mkdir %s failed", dir)
	}

	// Write to a sibling temp file and rename so a watching FileSource never
	// observes a partially written document.
	tmp, err := os.CreateTemp(dir, ".gs-console-*.tmp")
	if err != nil {
		return PublishResult{}, errutil.Explain(err, "file backend: create temp file in %s failed", dir)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err = tmp.Write(content); err != nil {
		_ = tmp.Close()
		return PublishResult{}, errutil.Explain(err, "file backend: write %s failed", path)
	}
	if err = tmp.Close(); err != nil {
		return PublishResult{}, errutil.Explain(err, "file backend: close %s failed", path)
	}
	if err = os.Rename(tmpPath, path); err != nil {
		return PublishResult{}, errutil.Explain(err, "file backend: rename to %s failed", path)
	}
	cleanup = false

	return PublishResult{
		Address: path,
		Version: source.ContentVersion(content),
	}, nil
}
