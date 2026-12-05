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
smoke_require_docker() {
    if ! command -v docker >/dev/null 2>&1; then
        echo "WARNING: docker not found — skipping"
        exit 0
    fi
    if docker compose version >/dev/null 2>&1; then
        SMOKE_COMPOSE=(docker compose)
    elif command -v docker-compose >/dev/null 2>&1; then
        SMOKE_COMPOSE=(docker-compose)
    else
        echo "WARNING: docker compose not available — skipping"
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
        if (exec 3<>"/dev/tcp/${host}/${port}") 2>/dev/null; then
            exec 3>&- 3<&- 2>/dev/null || true
            return 0
        fi
        sleep 1
    done
    echo "ERROR: ${host}:${port} did not come up in ${secs}s" >&2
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
# echo the output (also left in SMOKE_OUT for the caller to grep), and exit
# non-zero when the build, the example, or the watchdog fails.
#
# The example is built and run as a binary rather than through "go run": the
# examples exit by sending themselves SIGTERM (gs.RunSmoke), which gs turns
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
        exit 1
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
        exit "${rc}"
    fi
}
