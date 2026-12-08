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
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/clients/config_client"
	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
	"go-spring.org/cloud/governance/capability/source"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

const defaultNacosGroup = "DEFAULT_GROUP"

// nacosPublisher reads and writes governance documents in Nacos using the
// exact dataId layout expected by starter-governance-nacos.
type nacosPublisher struct{}

func (nacosPublisher) dial(cfg BackendConfig) (config_client.IConfigClient, error) {
	addrs := splitAddrs(cfg.Server)
	if len(addrs) == 0 {
		return nil, errutil.Explain(nil, "nacos backend: server is required (e.g. 127.0.0.1:8848)")
	}
	timeout, err := cfg.parseTimeout()
	if err != nil {
		return nil, err
	}

	servers := make([]constant.ServerConfig, 0, len(addrs))
	for _, addr := range addrs {
		host, port, splitErr := netutil.SplitHostPort(addr)
		if splitErr != nil {
			return nil, errutil.Explain(splitErr, "nacos backend: parse server %q failed", addr)
		}
		servers = append(servers, *constant.NewServerConfig(host, port))
	}

	// Redirect Nacos SDK log/cache directories into the OS temp folder so
	// running gs-console never litters the user's working directory.
	baseDir := filepath.Join(os.TempDir(), "gs-console-nacos")
	logDir := filepath.Join(baseDir, "log")
	cacheDir := filepath.Join(baseDir, "cache")
	_ = os.MkdirAll(logDir, 0o755)
	_ = os.MkdirAll(cacheDir, 0o755)

	clientCfg := constant.NewClientConfig(
		constant.WithNamespaceId(strings.TrimSpace(cfg.Namespace)),
		constant.WithUsername(cfg.Username),
		constant.WithPassword(cfg.Password),
		constant.WithTimeoutMs(uint64(timeout/time.Millisecond)),
		constant.WithNotLoadCacheAtStart(true),
		constant.WithLogDir(logDir),
		constant.WithCacheDir(cacheDir),
		constant.WithLogLevel("error"),
	)

	cli, err := clients.NewConfigClient(vo.NacosClientParam{
		ClientConfig:  clientCfg,
		ServerConfigs: servers,
	})
	if err != nil {
		return nil, errutil.Explain(err, "nacos backend: connect %s failed", cfg.Server)
	}
	return cli, nil
}

func nacosGroup(cfg BackendConfig) string {
	if g := strings.TrimSpace(cfg.Group); g != "" {
		return g
	}
	return defaultNacosGroup
}

// nacosConfigType maps a dataId extension to the Nacos console syntax type.
func nacosConfigType(dataID string) string {
	switch strings.ToLower(filepath.Ext(dataID)) {
	case ".yaml", ".yml":
		return "yaml"
	case ".json":
		return "json"
	case ".toml":
		return "toml"
	default:
		return "properties"
	}
}

func (p nacosPublisher) Get(_ context.Context, root string, cfg BackendConfig) (ReadResult, error) {
	cfg.Kind = "nacos"
	dataID, err := cfg.ResolveAddress(root)
	if err != nil {
		return ReadResult{}, err
	}
	group := nacosGroup(cfg)
	cli, err := p.dial(cfg)
	if err != nil {
		return ReadResult{}, err
	}
	defer cli.CloseClient()

	address := group + "/" + dataID
	content, err := cli.GetConfig(vo.ConfigParam{
		DataId: dataID,
		Group:  group,
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not exist") {
			return ReadResult{Address: address, Found: false}, nil
		}
		return ReadResult{}, errutil.Explain(err, "nacos backend: get %s failed", address)
	}
	if content == "" {
		return ReadResult{Address: address, Found: false}, nil
	}
	return ReadResult{
		Address: address,
		Found:   true,
		Content: content,
		Version: source.ContentVersion([]byte(content)),
	}, nil
}

func (p nacosPublisher) Put(_ context.Context, root string, cfg BackendConfig, content []byte) (PublishResult, error) {
	cfg.Kind = "nacos"
	dataID, err := cfg.ResolveAddress(root)
	if err != nil {
		return PublishResult{}, err
	}
	group := nacosGroup(cfg)
	cli, err := p.dial(cfg)
	if err != nil {
		return PublishResult{}, err
	}
	defer cli.CloseClient()

	address := group + "/" + dataID
	ok, err := cli.PublishConfig(vo.ConfigParam{
		DataId:  dataID,
		Group:   group,
		Content: string(content),
		Type:    nacosConfigType(dataID),
	})
	if err != nil {
		return PublishResult{}, errutil.Explain(err, "nacos backend: publish %s failed", address)
	}
	if !ok {
		return PublishResult{}, errutil.Explain(nil, "nacos backend: publish %s returned false", address)
	}
	return PublishResult{
		Address: address,
		Version: source.ContentVersion(content),
	}, nil
}
