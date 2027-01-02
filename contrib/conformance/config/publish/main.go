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

// Command publish is the config conformance probe's companion: it writes or
// deletes one configuration document on the backend named on the command line,
// so check.sh can drive every backend through the same set/delete calls.
//
// Usage:
//
//	publish <backend> [--namespace <id>] set <key> <content>
//	publish <backend> [--namespace <id>] delete <key>
//
// The key is the backend's own knob: a Nacos data id, a Consul/etcd key, a
// Vault secret path under the secret mount, an Apollo namespace, or a file
// path.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	StarterNacos "go-spring.org/starter-nacos"
	clientv3 "go.etcd.io/etcd/client/v3"
)

func main() {
	args := os.Args[1:]
	namespace := ""
	pos := args[:0]
	for i := 0; i < len(args); i++ {
		if args[i] == "--namespace" && i+1 < len(args) {
			namespace = args[i+1]
			i++
			continue
		}
		pos = append(pos, args[i])
	}
	args = pos
	if len(args) < 2 {
		usage()
	}
	backend := args[0]
	switch {
	case args[1] == "set" && len(args) == 4:
		if err := set(backend, namespace, args[2], args[3]); err != nil {
			fail(err)
		}
	case args[1] == "delete" && len(args) == 3:
		if err := del(backend, namespace, args[2]); err != nil {
			fail(err)
		}
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: publish <backend> [--namespace <id>] set <key> <content> | delete <key>")
	os.Exit(2)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "publish:", err)
	os.Exit(1)
}

func set(backend, namespace, key, content string) error {
	switch backend {
	case "apollo":
		return apolloControl("publish", key, []byte(content))
	case "consul":
		return consulKV(http.MethodPut, key, []byte(content))
	case "etcd":
		cli, err := etcdClient()
		if err != nil {
			return err
		}
		defer func() { _ = cli.Close() }()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err = cli.Put(ctx, key, content)
		return err
	case "file":
		if err := os.MkdirAll(filepath.Dir(key), 0o755); err != nil {
			return err
		}
		return os.WriteFile(key, []byte(content), 0o644)
	case "k8s":
		return k8sControl("publish", []byte(content))
	case "nacos":
		cli, err := nacosClient(namespace)
		if err != nil {
			return err
		}
		defer func() { _ = cli.Close() }()
		return nacosRetry(func() error {
			ok, err := cli.PublishConfig(context.Background(), vo.ConfigParam{
				DataId:  key,
				Group:   "DEFAULT_GROUP",
				Content: content,
			})
			if err == nil && !ok {
				err = fmt.Errorf("nacos rejected the publish")
			}
			return err
		})
	case "vault":
		return vaultData(http.MethodPost, key, content)
	default:
		return fmt.Errorf("unknown backend %q", backend)
	}
}

func del(backend, namespace, key string) error {
	switch backend {
	case "apollo":
		return apolloControl("delete", key, nil)
	case "consul":
		return consulKV(http.MethodDelete, key, nil)
	case "etcd":
		cli, err := etcdClient()
		if err != nil {
			return err
		}
		defer func() { _ = cli.Close() }()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err = cli.Delete(ctx, key)
		return err
	case "file":
		if err := os.Remove(key); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	case "k8s":
		return k8sControl("delete", nil)
	case "nacos":
		cli, err := nacosClient(namespace)
		if err != nil {
			return err
		}
		defer func() { _ = cli.Close() }()
		return nacosRetry(func() error {
			ok, err := cli.DeleteConfig(context.Background(), vo.ConfigParam{
				DataId: key,
				Group:  "DEFAULT_GROUP",
			})
			if err == nil && !ok {
				err = fmt.Errorf("nacos rejected the delete")
			}
			return err
		})
	case "vault":
		return vaultData(http.MethodDelete, key, "")
	default:
		return fmt.Errorf("unknown backend %q", backend)
	}
}

// apolloControl mutates the mock-apollo server's namespace store.
func apolloControl(action, namespace string, content []byte) error {
	u := "http://127.0.0.1:18080/" + action + "?namespace=" + url.QueryEscape(namespace)
	resp, err := http.Post(u, "text/plain", bytes.NewReader(content))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return checkStatus(resp)
}

// k8sControl mutates the mock-k8s server's ConfigMap store.
func k8sControl(action string, content []byte) error {
	resp, err := http.Post("http://127.0.0.1:18081/"+action, "text/plain", bytes.NewReader(content))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return checkStatus(resp)
}

// consulKV writes or deletes a Consul KV entry through the agent HTTP API.
func consulKV(method, key string, content []byte) error {
	req, err := http.NewRequest(method, "http://127.0.0.1:8500/v1/kv/"+key, bytes.NewReader(content))
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return checkStatus(resp)
}

// etcdClient connects to the conformance etcd's client port.
func etcdClient() (*clientv3.Client, error) {
	return clientv3.New(clientv3.Config{
		Endpoints:   []string{"127.0.0.1:2379"},
		DialTimeout: 5 * time.Second,
	})
}

// vaultData writes or deletes the latest version of a KV v2 secret whose
// single "application.properties" field carries content.
func vaultData(method, path, content string) error {
	token := os.Getenv("VAULT_TOKEN")
	if token == "" {
		return fmt.Errorf("VAULT_TOKEN is not set")
	}
	u := "http://127.0.0.1:8200/v1/secret/data/" + path
	var body io.Reader
	if method == http.MethodPost {
		payload, err := json.Marshal(map[string]any{
			"data": map[string]string{"application.properties": content},
		})
		if err != nil {
			return err
		}
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("X-Vault-Token", token)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return checkStatus(resp)
}

// nacosClient builds a Nacos config client; namespace selects the public
// namespace when empty.
func nacosClient(namespace string) (*StarterNacos.ConfigClient, error) {
	return StarterNacos.NewConfigClient(StarterNacos.Settings{
		Servers:   []string{"127.0.0.1:8848"},
		Namespace: namespace,
		Timeout:   5 * time.Second,
	})
}

// nacosRetry retries op for up to 20s: the SDK's gRPC client is created
// asynchronously, so an early call fails with "client not connected".
func nacosRetry(op func() error) error {
	deadline := time.Now().Add(20 * time.Second)
	for {
		err := op()
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func checkStatus(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
	return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
}
