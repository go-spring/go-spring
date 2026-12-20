#!/usr/bin/env bash
#
# Smoke test for starter-config-vault. Brings up a dev-mode Vault via docker
# compose, runs the example (which self-asserts and exits non-zero on failure),
# then tears the container down. Skipped gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d

# Wait for the Vault health endpoint (a raw TCP probe accepts before Vault can
# serve). Dev-mode Vault boots quickly; allow up to 30s for the image to start.
echo "== waiting for the service to be ready =="
for _ in $(seq 1 30); do
    if curl -fsS "http://127.0.0.1:8200/v1/sys/health" >/dev/null 2>&1; then
        break
    fi
    sleep 1
done

export VAULT_TOKEN=root
# AES key for decrypting the demo.password=ENC(aes:...) property (see
# spring/conf/decrypt/aes). Base64 of the 16-byte key "1234567890123456";
# a real deployment supplies the key out of band (mounted Secret, Vault
# Agent sink) — it is inlined here only to keep the smoke test self-contained.
export GS_CONFIG_DECRYPT_AES_KEY="MTIzNDU2Nzg5MDEyMzQ1Ng=="
smoke_run_go_example 60
echo "== OK =="
exit 0
