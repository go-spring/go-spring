#!/usr/bin/env bash
#
# Regenerates the Apache Thrift stubs under proto/ from echo.thrift. Run this
# after editing echo.thrift. Requires the Apache Thrift compiler on PATH; the
# committed output is from 0.16.0.
#
# The committed copy also swaps the compiler's fmt.Errorf in the two
# required-field checks for errutil.Explain; re-apply that edit by hand after
# regenerating.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

mkdir -p proto
thrift --gen go -o proto echo.thrift
