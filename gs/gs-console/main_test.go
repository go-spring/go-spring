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
	"bytes"
	"strings"
	"testing"
)

func TestRootCmd_VersionContract(t *testing.T) {
	cmd := newRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--version"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("--version failed: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected exactly 2 lines from --version, got %d: %q", len(lines), out.String())
	}
	if lines[0] != toolDesc || lines[1] != ToolVersion {
		t.Fatalf("unexpected --version lines: %q", lines)
	}
}

func TestRootCmd_VerboseFlag(t *testing.T) {
	cmd := newRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"-vv", "--version"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("-vv --version failed: %v", err)
	}
	v, err := cmd.Flags().GetCount("verbose")
	if err != nil || v != 2 {
		t.Fatalf("expected verbose count=2, got (%d, %v)", v, err)
	}
}
