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

// This example demonstrates three capabilities together:
//
//  1. The Vault remote configuration provider and its secret -> bean
//     hot-reload link. app.properties imports a config document from a Vault
//     KV secret via spring.config.import=optional:vault:.../secret/gs-config-demo.
//     A connection pool binds the whole pool.* subtree to a single
//     gs.Dync[PoolConfig] field (see pool.go); when the example writes new
//     values to Vault, the provider's polling watcher triggers a property
//     refresh and the pool's bound field updates without a restart.
//     Connections that exceed pool.max-conn-age or were dialed under an older
//     config are retired.
//
//  2. Property-level decryption (Jasypt ENC(...) equivalent). The imported
//     document also carries demo.password=ENC(aes:<ciphertext>), which the conf
//     binding pipeline decrypts with the AES key from GS_CONFIG_DECRYPT_AES_KEY
//     before binding, so the bean only ever sees the plaintext.
//
// The Vault client below is built directly from the SDK rather than injected,
// keeping the demonstration focused on the provider, decryption, and refresh
// link.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/hashicorp/vault/api"
	"go-spring.org/log"
	"go-spring.org/spring/conf/decrypt/aes"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/smoke"
	_ "go-spring.org/starter-config-vault"
	"go-spring.org/stdlib/errutil"
	// Blank-import registers the "vault" config provider, consumable via
	// spring.config.import with live hot-reload.
)

const (
	vaultAddr  = "http://127.0.0.1:8200"
	vaultToken = "root" // dev-mode root token, see check.sh
	mount      = "secret"
	secretPath = "gs-config-demo"
	docField   = "application.properties"
)

// Demo binds the decrypted secret field. It is registered as a root object so
// the container creates it eagerly.
type Demo struct {
	Password gs.Dync[string] `value:"${demo.password:=none}"`
}

func main() {
	demoBean := gs.Provide(&Demo{}).As[gs.Rooter]()
	demo := demoBean.Interface().(*Demo)
	poolBean := gs.Provide(&Pool{}).As[gs.Rooter]()
	pool := poolBean.Interface().(*Pool)
	// Print on every change so a manual run (-manual) can watch the hot-reload
	// happen; the self-test reads the fields directly.
	demo.Password.OnChanged(func(newVal, oldVal string) {
		if newVal != oldVal {
			fmt.Printf("demo.password: %q -> %q\n", oldVal, newVal)
		}
	})
	pool.Cfg.OnChanged(func(newVal, oldVal PoolConfig) {
		fmt.Printf("pool config: %+v -> %+v\n", oldVal, newVal)
	})

	smoke.Main(func() {
		time.Sleep(500 * time.Millisecond)
		runTest(demo, pool)
	}, "Follow the README commands in another terminal.")
}

func runTest(d *Demo, p *Pool) {
	ctx := context.Background()

	// Every document published in the pool scenario also carries the
	// encrypted password, so each refresh re-exercises decryption.
	const wantPassword = "topsecret"
	enc, err := aes.Encrypt(wantPassword)
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "encrypt failed")
		os.Exit(1)
	}
	publishWithPassword := func(cfg PoolConfig) error {
		return publish(ctx, poolProperties(cfg)+fmt.Sprintf("demo.password=ENC(aes:%s)\n", enc))
	}

	// The provider's polling watcher triggers a property refresh on each
	// publish, which re-fetches the secret, decrypts the ENC value, and
	// updates the bound gs.Dync fields atomically. Once the pool has seen
	// the config of a refresh, the password from the same refresh is
	// committed too.
	runPoolTest(p, publishWithPassword)
	if got := d.Password.Value(); got != wantPassword {
		log.Error(ctx, log.TagAppDef, errutil.Explain(nil, "password=%q want=%q", got, wantPassword), "decrypted password mismatch")
		os.Exit(1)
	}
	fmt.Println("decrypted password:", d.Password.Value())
}

// publish writes the config document to the Vault KV v2 secret.
func publish(ctx context.Context, doc string) error {
	cfg := api.DefaultConfig()
	cfg.Address = vaultAddr
	cli, err := api.NewClient(cfg)
	if err != nil {
		return err
	}
	cli.SetToken(vaultToken)
	_, err = cli.KVv2(mount).Put(ctx, secretPath, map[string]any{docField: doc})
	return err
}

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
//
// Note: the Vault token and the AES decrypt key are read from the environment
// (VAULT_TOKEN, GS_CONFIG_DECRYPT_AES_KEY); export both before running, as
// check.sh does.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	err := os.Chdir(execDir)
	if err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
