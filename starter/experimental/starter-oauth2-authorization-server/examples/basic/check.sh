#!/usr/bin/env bash
#
# Smoke test for starter-oauth2-authorization-server. The authorization server signs with a
# shared HMAC secret, so there is no external identity provider: the example
# drives the full authorization_code + PKCE flow in-process (authorize -> code
# -> token), has the resource server validate the issued token, then exercises
# refresh_token, client_credentials, a PKCE mismatch, /jwks, and the CORS/CSRF
# filter chain — exiting non-zero on any failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
echo "== OK =="
exit 0
