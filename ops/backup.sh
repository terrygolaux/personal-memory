#!/bin/sh
set -eu
umask 077
# Snapshot SQLite online. Never stop/restart MCP and never start Neo4j.
: "${AGE_RECIPIENT:?Set the public age recipient; keep its private key off this Pi}"
command -v age >/dev/null
mkdir -p backups
chmod 700 backups
scratch=$(mktemp -d ./backups/.snapshot-XXXXXX)
chmod 700 "$scratch"
cleanup() { rm -rf "$scratch"; }
trap cleanup EXIT HUP INT TERM
# The helper inherits the MCP's resource limits and mounts the same SQLite volume.
# Its backup command checks the existing DB and uses a consistent VACUUM INTO.
docker compose run --rm --no-deps --pull never -T \
  -v "$(pwd)/$scratch:/backups" mcp backup /backups/memory.sqlite
stamp=$(date -u +%Y%m%dT%H%M%SZ)
age -r "$AGE_RECIPIENT" -o "$scratch/encrypted.age" "$scratch/memory.sqlite"
# Publish only a completed encrypted archive; a failure removes the partial file.
mv "$scratch/encrypted.age" "backups/memory-$stamp.sqlite.age"
printf 'Encrypted backup: backups/memory-%s.sqlite.age\n' "$stamp"
# Retention and off-Pi replication are explicit operator choices.
