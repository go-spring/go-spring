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
	"context"
	"fmt"
	"io"

	"github.com/minio/minio-go/v7"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterS3 "go-spring.org/starter-s3"
)

const bucket = "go-spring-example"

type Service struct {
	Client *StarterS3.Client `autowire:"a"`
}

func main() {
	// Here `s` is not referenced by any other object,
	// so we need to register it as a root object.
	gs.Provide(&Service{}).As[gs.Rooter]()

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// runTest exercises the object-storage round trip: put an object, read it
// back, stat it, and remove it again.
func runTest(ctx context.Context, ts *struct {
	Service *Service `autowire:""`
}) {
	s := ts.Service

	exists, err := s.Client.BucketExists(ctx, bucket)
	if err != nil {
		smoke.Fail("BUCKETExists failed: %v", err)
	}
	if !exists {
		if err = s.Client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			smoke.Fail("MakeBucket failed: %v", err)
		}
	}

	content := []byte("hello go-spring s3")
	if _, err = s.Client.PutObject(ctx, bucket, "hello.txt",
		bytes.NewReader(content), int64(len(content)),
		minio.PutObjectOptions{ContentType: "text/plain"}); err != nil {
		smoke.Fail("PutObject failed: %v", err)
	}

	obj, err := s.Client.GetObject(ctx, bucket, "hello.txt", minio.GetObjectOptions{})
	if err != nil {
		smoke.Fail("GetObject failed: %v", err)
	}
	got, err := io.ReadAll(obj)
	_ = obj.Close()
	if err != nil || !bytes.Equal(got, content) {
		smoke.Fail("READBACK failed: err=%v, got=%q", err, got)
	}

	if _, err = s.Client.StatObject(ctx, bucket, "hello.txt", minio.StatObjectOptions{}); err != nil {
		smoke.Fail("StatObject failed: %v", err)
	}
	if err = s.Client.RemoveObject(ctx, bucket, "hello.txt", minio.RemoveObjectOptions{}); err != nil {
		smoke.Fail("RemoveObject failed: %v", err)
	}

	fmt.Println("Object round trip OK:", string(got))
}
