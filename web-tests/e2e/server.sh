#!/usr/bin/env bash
# Start the local graph harness on a fresh fictional database for Playwright.
# Everything lives in a private temporary directory removed on exit.
set -euo pipefail
cd "$(dirname "$0")/../.."
umask 077
port=${WEB_E2E_PORT:?WEB_E2E_PORT is required}
metadata=${WEB_E2E_METADATA:?WEB_E2E_METADATA is required}
tags='graphdev sqlite_fts5 sqlite_omit_load_extension netgo osusergo'
work=$(mktemp -d "${TMPDIR:-/tmp}/personal-memory-e2e.XXXXXX")
trap 'rm -rf "$work"' EXIT
CGO_ENABLED=1 go build -tags "$tags" -o "$work/webfixture" ./internal/testsupport/webfixture
CGO_ENABLED=1 go build -tags "$tags" -o "$work/graphdev" ./internal/testsupport/graphdev
"$work/webfixture" -db "$work/memory.sqlite" >/dev/null
mkdir -p "$(dirname "$metadata")"
rm -f "$metadata"
# La suite enchaîne bien plus de 240 lectures par minute, la limite de production.
"$work/graphdev" -write -requests-per-minute 100000 -db "$work/memory.sqlite" -assets internal/server/web -metadata "$metadata" -listen "127.0.0.1:$port" &
server=$!
trap 'kill "$server" 2>/dev/null; wait "$server" 2>/dev/null; rm -rf "$work"' EXIT
trap 'exit 0' TERM INT
wait "$server"
