#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
find . -type f -name '*.go' ! -name '*_storeypole_test.go' ! -path './.git/*' \
  -exec awk 'FNR == 501 { print FILENAME " exceeds 500 lines"; failed = 1 } END { exit failed }' {} +
