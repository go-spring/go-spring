#!/usr/bin/env bash
#
# Smoke test for starter-oauth2-resourceserver. The example runs a stand-in
# identity provider inside its own process (discovery document + JWKS, with key
# rotation), so there is no external dependency — it mints its own tokens and
# self-asserts all three key sources (secret, jwk-set-uri, issuer-uri), the
# algorithm-confusion refusal and the rotated-key pickup, exiting non-zero on
# failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
echo "== OK =="
exit 0
