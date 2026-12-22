#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
go_bin=${GRAPH_DEV_GO_BIN:-go}
local_dir=data/graph-dev
[[ -f "$local_dir/memory.sqlite" ]] || { echo 'Copie locale absente : préparer data/graph-dev/memory.sqlite avant le lancement.' >&2; exit 1; }
command -v "$go_bin" >/dev/null || { echo 'Go introuvable. Utiliser mise exec -- ./scripts/dev-graph.sh ou définir GRAPH_DEV_GO_BIN.' >&2; exit 1; }
chmod 700 data "$local_dir"
chmod 600 "$local_dir/memory.sqlite"
CGO_ENABLED=1 "$go_bin" build -tags 'graphdev sqlite_fts5 sqlite_omit_load_extension netgo osusergo' -o "$local_dir/graph-dev" ./internal/testsupport/graphdev
write_flags=()
if [[ "${GRAPH_DEV_WRITE:-0}" == 1 ]]; then write_flags=(-write); fi
exec "$local_dir/graph-dev" "${write_flags[@]}" -db "$local_dir/memory.sqlite" -assets internal/server/web -metadata "$local_dir/server.json" -listen 127.0.0.1:13001
