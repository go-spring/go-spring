#!/usr/bin/env bash
#
# Shared helpers for example smoke scripts (check.sh / smoke-test.sh). Source it
# from the script's own directory; it defines functions only and runs nothing:
#
#     source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
#
# Every helper speaks the same vocabulary: "== ... ==" progress lines on stdout,
# WARNING when the run is skipped because a tool is missing, ERROR on stdout's
# stderr twin when a precondition never came true.
#
# Helpers that need docker call "compose", defined by smoke_require_docker from
# whichever flavour is installed (v2 plugin or standalone docker-compose).

# One EXIT trap for the whole script: drops the captured example output and,
# once smoke_require_docker has run, tears the compose project down. A script
# with more to undo redefines smoke_cleanup the same way (keep the first line).
smoke_cleanup() {
    rm -f "${SMOKE_OUT:-}" "${SMOKE_BIN:-}"
    [ -z "${SMOKE_COMPOSE_DOWN:-}" ] || compose down -v >/dev/null 2>&1 || true
}
trap smoke_cleanup EXIT

# smoke_require_docker [COMPOSE ARGS...] — skip (exit 0) unless docker and a
# compose flavour exist. Defines compose() around whichever is installed,
# prepending COMPOSE ARGS to every invocation (e.g. -p my-project, or
# -f path/to/docker-compose.yml to use a file outside the cwd), and tears the
# project down with "compose down -v" when the script exits.
#
# SMOKE_REQUIRE_DOCKER=1 turns the skip into a failure: a gate must not report
# green for a smoke it did not run.
smoke_require_docker() {
    local missing=""
    if ! command -v docker >/dev/null 2>&1; then
        missing="docker not found"
    elif docker compose version >/dev/null 2>&1; then
        SMOKE_COMPOSE=(docker compose)
    elif command -v docker-compose >/dev/null 2>&1; then
        SMOKE_COMPOSE=(docker-compose)
    else
        missing="docker compose not available"
    fi
    if [ -n "$missing" ]; then
        if [ "${SMOKE_REQUIRE_DOCKER:-}" = "1" ]; then
            echo "ERROR: $missing and SMOKE_REQUIRE_DOCKER=1" >&2
            exit 1
        fi
        echo "WARNING: $missing — skipping"
        exit 0
    fi
    SMOKE_COMPOSE+=("$@")
    compose() { "${SMOKE_COMPOSE[@]}" "$@"; }
    SMOKE_COMPOSE_DOWN=1
}

# smoke_wait_tcp HOST PORT [SECS=30] — block until the port accepts a
# connection; exit 1 if it never does.
smoke_wait_tcp() {
    local host="$1" port="$2" secs="${3:-30}"
    echo "== waiting for ${host}:${port} =="
    for _ in $(seq 1 "${secs}"); do
        # The descriptor lives and dies inside the subshell; closing it in the
        # caller would be a redirection error on an unopened fd, which ends a
        # non-interactive bash (3.2 at least) however it is guarded.
        if (exec 3<>"/dev/tcp/${host}/${port}") 2>/dev/null; then
            return 0
        fi
        sleep 1
    done
    echo "ERROR: ${host}:${port} did not come up in ${secs}s" >&2
    exit 1
}

# smoke_wait_http URL [SECS=30] [MATCH] — block until curl fetches URL with a
# 2xx response and, when MATCH is given, the body contains it. URL may name
# several whitespace-separated alternatives; each round probes all of them, so
# a service reachable only on one protocol variant still succeeds. Exit 1 when
# curl is unavailable or no candidate becomes ready within SECS. Each request
# is capped by the remaining budget so a hung socket cannot swallow the timeout.
smoke_wait_http() {
    local urls="$1" secs="${2:-30}" match="${3:-}"
    if ! command -v curl >/dev/null 2>&1; then
        echo "ERROR: curl not found; cannot wait for ${urls}" >&2
        exit 1
    fi
    echo "== waiting for ${urls} =="
    local deadline=$((SECONDS + secs)) url body remaining
    while :; do
        for url in ${urls}; do
            remaining=$((deadline - SECONDS))
            [ "${remaining}" -gt 0 ] || break
            [ "${remaining}" -le 5 ] || remaining=5
            if body="$(curl -fsS --connect-timeout 2 --max-time "${remaining}" "${url}" 2>/dev/null)"; then
                if [ -z "${match}" ] || printf '%s' "${body}" | grep -qiF -- "${match}"; then
                    return 0
                fi
            fi
        done
        [ "${SECONDS}" -ge "${deadline}" ] && break
        sleep 1
    done
    echo "ERROR: ${urls} did not become ready in ${secs}s${match:+ (want: ${match})}" >&2
    exit 1
}

# smoke_wait_healthy CONTAINER [SECS=90] — block until the container's Docker
# health check reports "healthy" (the port usually opens before the server can
# serve); exit 1 if it never does.
smoke_wait_healthy() {
    local name="$1" secs="${2:-90}" status=""
    echo "== waiting for ${name} to become healthy =="
    for ((i = 0; i < secs; i += 2)); do
        status="$(docker inspect -f '{{.State.Health.Status}}' "${name}" 2>/dev/null || true)"
        [ "${status}" = "healthy" ] && return 0
        sleep 2
    done
    echo "ERROR: ${name} not healthy after ${secs}s (last: ${status:-none})" >&2
    docker inspect -f '{{.State.Health.Status}} {{range .State.Health.Log}}{{.ExitCode}}:{{.Output}}{{end}}' "${name}" >&2 2>/dev/null || true
    exit 1
}

# smoke_run_go_example [SECS=60] [GO ARGS...] — build the example in the
# current directory (GO ARGS go to "go build"), run the binary with a watchdog,
# echo the output (also left in SMOKE_OUT for the caller to grep), and return
# non-zero when the build, the example, or the watchdog fails. Under the
# scripts' "set -e" that ends the smoke; a caller that expects a non-zero exit
# (a crash-restart test) can catch the status with "|| rc=$?".
#
# The example is built and run as a binary rather than through "go run": the
# examples exit by sending themselves SIGTERM (smoke.Main), which gs turns
# into a graceful exit 0 — but "go run" intermittently reports that as
# "signal: terminated" and exits 1, failing the smoke test on a passing run.
smoke_run_go_example() {
    local secs="$1"; shift
    local rc=0
    echo "== example boot =="
    SMOKE_OUT="$(mktemp)"
    SMOKE_BIN="$(mktemp)"
    rm -f "${SMOKE_BIN}"
    if ! go build ${GOFLAGS:-} -o "${SMOKE_BIN}" "$@" . >"${SMOKE_OUT}" 2>&1; then
        cat "${SMOKE_OUT}"
        echo "== BUILD FAILED ==" >&2
        return 1
    fi
    "${SMOKE_BIN}" >"${SMOKE_OUT}" 2>&1 &
    local pid=$!
    ( sleep "${secs}"; kill -9 "${pid}" 2>/dev/null ) &
    local watchdog=$!
    wait "${pid}" 2>/dev/null || rc=$?
    kill "${watchdog}" 2>/dev/null || true
    wait "${watchdog}" 2>/dev/null || true
    cat "${SMOKE_OUT}"
    if [ "${rc}" -ne 0 ]; then
        echo "== FAILED ==" >&2
        return "${rc}"
    fi
}
