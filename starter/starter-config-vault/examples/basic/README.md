# starter-config-vault Example

Vault encrypted config management with starter-config-vault.

## Features

- **Encrypted config**: Read encrypted config items from Vault
- **Config decryption**: Decrypt config values via AES key
- **Config hot reload**: The app picks up changes in real time after publishing new encrypted values

> Requires a running Vault service. `check.sh` starts Vault via docker compose.

## How the pool follows dynamic config

The pool has no refresh logic of its own: every connection is stamped with the `PoolConfig` it was dialed with, and `Get`/`Put` close a connection that is older than `pool.max-conn-age` or whose stamp differs from the current `gs.Dync` value. See the [starter-config-file example](../../starter-config-file/examples/basic/conf/app.properties/README.md) for the full walkthrough; `pool.go` and `poolflow.go` here are byte-identical copies of it.

## Manual Testing

```bash
cd starter-config-vault/examples/basic/README_CN.md
go run . -manual
```

Vault must be running first, and the token plus the AES decrypt key must be in
the environment (see `check.sh`):
```bash
# Start Vault
docker compose up -d

export VAULT_TOKEN=root
export GS_CONFIG_DECRYPT_AES_KEY=MTIzNDU2Nzg5MDEyMzQ1Ng==

# Run example (manual mode, keeps running)
go run . -manual
```

The service keeps running. Press `Ctrl+C` to stop.

In another terminal, publish a new document and watch the pool config print:

```bash
curl -fsS -X POST -H "X-Vault-Token: $VAULT_TOKEN" \
  -d '{"data":{"application.properties":"pool.max-idle=2\npool.max-conn-age=1h\n"}}' \
  http://127.0.0.1:8200/v1/secret/data/gs-config-demo
# prints: pool config: {MaxIdle:4 MaxConnAge:2s} -> {MaxIdle:4 MaxConnAge:1h0m0s}
```

Without `-manual` the example runs the pool scenario against documents that each
also carry an encrypted property, so every refresh re-exercises decryption, prints
`pool self-test passed` and `decrypted password: topsecret`, and exits:

```bash
go run .
```

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Vault via docker compose, runs the example and verifies config refresh, exit code 0 means pass.