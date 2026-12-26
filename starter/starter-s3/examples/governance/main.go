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

// Package main is starter-s3's governance example: outbound timeout, retry,
// circuit-breaker and rate-limit rules are read from conf/*.properties through
// FileSources and update the running client without a restart.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/minio/minio-go/v7"
	"go-spring.org/cloud/governance/dataplane/outbound/chain"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterS3 "go-spring.org/starter-s3"
)

const bucket = "go-spring-example"

type Service struct {
	Client *StarterS3.Client `autowire:"a"`
}

func main() {
	// minio-go retries non-context request errors internally (up to MaxRetry).
	// Governance owns retries here, so leave one attempt; otherwise a rate-limit
	// rejection would be retried away inside minio and never reach the caller.
	minio.MaxRetry = 1

	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "the governance smoke runs once on startup and exits.")
}

func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	client := ts.Service.Client

	exists, err := client.BucketExists(ctx, bucket)
	if err != nil {
		smoke.Fail("baseline bucket check: %v", err)
	}
	if !exists {
		if err = client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			smoke.Fail("baseline make bucket: %v", err)
		}
	}

	call := func() error {
		_, err := client.BucketExists(ctx, bucket)
		return err
	}
	// putCall streams a small object; the smoke disables minio's own retry loop
	// (minio.MaxRetry = 1) so governance rejections reach the caller.
	putCall := func() error {
		r := &slowReader{data: []byte("rate limited")}
		_, err := client.PutObject(ctx, bucket, "rate.txt", r, int64(len(r.data)),
			minio.PutObjectOptions{ContentType: "text/plain"})
		return err
	}
	// slowCall streams an object through a delayed reader; the upload sits
	// inside the HTTP request, so the governance timeout can interrupt it.
	slowCall := func() error {
		r := &slowReader{data: []byte("slow upload"), delay: 500 * time.Millisecond}
		_, err := client.PutObject(ctx, bucket, "slow.txt", r, int64(len(r.data)),
			minio.PutObjectOptions{ContentType: "text/plain"})
		return err
	}

	original := snapshotRules()
	fail := func(format string, args ...any) {
		restoreRules(original)
		smoke.Fail(format, args...)
	}

	content := []byte("hello go-spring s3 governance")
	if _, err := client.PutObject(ctx, bucket, "hello.txt",
		&slowReader{data: content}, int64(len(content)),
		minio.PutObjectOptions{ContentType: "text/plain"}); err != nil {
		fail("baseline put: %v", err)
	}
	if err := call(); err != nil {
		fail("baseline call: %v", err)
	}
	_ = client.RemoveObject(ctx, bucket, "hello.txt", minio.RemoveObjectOptions{})

	// Hot reload timeout: a tiny timeout makes the slow upload fail with
	// ErrCallTimeout; the client honors context cancellation and aborts the
	// request. A generous budget lets the same slow upload complete.
	if err := applyAndWait("conf/timeoutretry.properties", tinyTimeoutRule, func() error {
		err := slowCall()
		if !errors.Is(err, chain.ErrCallTimeout) && !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("want timeout, got %v", err)
		}
		return nil
	}); err != nil {
		fail("timeout rule hot reload: %v", err)
	}
	if err := applyAndWait("conf/timeoutretry.properties", generousTimeoutRule, func() error {
		return slowCall()
	}); err != nil {
		fail("timeout rule restore: %v", err)
	}
	_ = client.RemoveObject(ctx, bucket, "slow.txt", minio.RemoveObjectOptions{})

	// Hot reload breaker: threshold 1 trips on one timeout failure, so the next
	// call fast-fails with ErrCircuitOpen without reaching MinIO.
	if err := applyAndWait("conf/timeoutretry.properties", tinyTimeoutRule, func() error {
		err := slowCall()
		if !errors.Is(err, chain.ErrCallTimeout) && !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("want timeout, got %v", err)
		}
		return nil
	}); err != nil {
		fail("timeout rule hot reload before breaker: %v", err)
	}
	if err := applyAndWait("conf/breaker.properties", tripBreakerRule, func() error {
		if err := slowCall(); errors.Is(err, chain.ErrCircuitOpen) {
			return nil
		}
		if err := slowCall(); errors.Is(err, chain.ErrCircuitOpen) {
			return nil
		}
		return fmt.Errorf("breaker did not open on timeout failure")
	}); err != nil {
		fail("breaker hot rule opens the circuit: %v", err)
	}
	// A changed breaker document resets the breaker table; restoring the timeout
	// budget lets calls through again.
	if err := applyAndWait("conf/breaker.properties", noTripBreakerRule, func() error {
		return call()
	}); err != nil {
		fail("breaker reset: %v", err)
	}
	if err := applyAndWait("conf/timeoutretry.properties", generousTimeoutRule, func() error {
		return slowCall()
	}); err != nil {
		fail("timeout rule restore after breaker: %v", err)
	}
	_ = client.RemoveObject(ctx, bucket, "slow.txt", minio.RemoveObjectOptions{})

	// Rate limit: a rule pushed while running turns part of a burst away with
	// ErrRateLimited.
	if err := applyAndWait("conf/ratelimit.properties", tightRateLimitRule, func() error {
		time.Sleep(1100 * time.Millisecond)
		var rejected int
		for range 15 {
			err := putCall()
			if errors.Is(err, chain.ErrRateLimited) {
				rejected++
			} else if err != nil {
				return fmt.Errorf("unexpected error: %v", err)
			}
		}
		if rejected == 0 {
			return fmt.Errorf("rate limit did not reject any call")
		}
		return nil
	}); err != nil {
		fail("rate limit hot reload: %v", err)
	}

	restoreRules(original)
}

// slowReader delays the first Read so a streaming PutObject behaves like a slow
// backend during the upload.
type slowReader struct {
	data    []byte
	delay   time.Duration
	delayed bool
}

func (r *slowReader) Read(p []byte) (int, error) {
	if !r.delayed {
		r.delayed = true
		if r.delay > 0 {
			time.Sleep(r.delay)
		}
	}
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

// applyAndWait rewrites the rule file until cond observes the new rule holding.
// The rewrite repeats so a filesystem event that raced the watcher's start is
// not lost.
func applyAndWait(path, body string, cond func() error) error {
	deadline := time.Now().Add(8 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			return err
		}
		if err := cond(); err == nil {
			return nil
		} else {
			last = err
		}
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Errorf("deadline exceeded: %v", last)
}

func snapshotRules() map[string][]byte {
	paths := []string{"conf/timeoutretry.properties", "conf/breaker.properties", "conf/ratelimit.properties"}
	out := make(map[string][]byte, len(paths))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			panic(err)
		}
		out[path] = data
	}
	return out
}

func restoreRules(files map[string][]byte) {
	for path, data := range files {
		_ = os.WriteFile(path, data, 0o600)
	}
}

const tinyTimeoutRule = `services[0].service=s3:127.0.0.1:19000
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=0
services[0].rules[0].timeout=50ms
`

const generousTimeoutRule = `services[0].service=s3:127.0.0.1:19000
services[0].rules[0].action.exact=-
services[0].rules[0].retry.max-retries=1
services[0].rules[0].timeout=2s
`

const tripBreakerRule = `services[0].service=s3:127.0.0.1:19000
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=1
services[0].rules[0].open-duration=30s
`

const noTripBreakerRule = `services[0].service=s3:127.0.0.1:19000
services[0].rules[0].action.exact=-
services[0].rules[0].error-threshold=100000
services[0].rules[0].open-duration=1s
`

const tightRateLimitRule = `services[0].service=s3:127.0.0.1:19000
services[0].rules[0].action.exact=-
services[0].rules[0].rate-limit=2
`
