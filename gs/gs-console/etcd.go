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

	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/stdlib/errutil"
	clientv3 "go.etcd.io/etcd/client/v3"
)

// etcdPublisher reads and writes governance documents in etcd v3 using the
// exact key layout expected by starter-governance-etcd.
type etcdPublisher struct{}

func (etcdPublisher) dial(ctx context.Context, cfg BackendConfig) (*clientv3.Client, context.CancelFunc, context.Context, error) {
	endpoints := splitAddrs(cfg.Endpoints)
	if len(endpoints) == 0 {
		return nil, nil, nil, errutil.Explain(nil, "etcd backend: endpoints is required (e.g. 127.0.0.1:2379)")
	}
	timeout, err := cfg.parseTimeout()
	if err != nil {
		return nil, nil, nil, err
	}
	opCtx, cancel := context.WithTimeout(ctx, timeout)
	cli, err := clientv3.New(clientv3.Config{
		Endpoints:   endpoints,
		Username:    cfg.Username,
		Password:    cfg.Password,
		DialTimeout: timeout,
		Context:     opCtx,
	})
	if err != nil {
		cancel()
		return nil, nil, nil, errutil.Explain(err, "etcd backend: connect %s failed", cfg.Endpoints)
	}
	return cli, cancel, opCtx, nil
}

func (p etcdPublisher) Get(ctx context.Context, root string, cfg BackendConfig) (ReadResult, error) {
	cfg.Kind = "etcd"
	key, err := cfg.ResolveAddress(root)
	if err != nil {
		return ReadResult{}, err
	}
	cli, cancel, opCtx, err := p.dial(ctx, cfg)
	if err != nil {
		return ReadResult{}, err
	}
	defer cancel()
	defer func() { _ = cli.Close() }()

	resp, err := cli.Get(opCtx, key)
	if err != nil {
		return ReadResult{}, errutil.Explain(err, "etcd backend: get %s failed", key)
	}
	if len(resp.Kvs) == 0 {
		return ReadResult{Address: key, Found: false}, nil
	}
	val := resp.Kvs[0].Value
	return ReadResult{
		Address: key,
		Found:   true,
		Content: string(val),
		Version: source.ContentVersion(val),
	}, nil
}

func (p etcdPublisher) Put(ctx context.Context, root string, cfg BackendConfig, content []byte) (PublishResult, error) {
	cfg.Kind = "etcd"
	key, err := cfg.ResolveAddress(root)
	if err != nil {
		return PublishResult{}, err
	}
	cli, cancel, opCtx, err := p.dial(ctx, cfg)
	if err != nil {
		return PublishResult{}, err
	}
	defer cancel()
	defer func() { _ = cli.Close() }()

	if _, err = cli.Put(opCtx, key, string(content)); err != nil {
		return PublishResult{}, errutil.Explain(err, "etcd backend: put %s failed", key)
	}
	return PublishResult{
		Address: key,
		Version: source.ContentVersion(content),
	}, nil
}
