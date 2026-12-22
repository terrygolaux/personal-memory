#!/usr/bin/env bash
# Copy an encrypted snapshot from the NAS to iCloud Drive, on demand, from the Mac.
#
# The Mac pulls through the Pi, so the Pi never gets access to iCloud. The file
# stays encrypted and no private key is needed. Nothing is ever deleted or
# overwritten in the destination.
#
# Usage: scripts/icloud-pull.sh [SNAPSHOT]   (default: latest NAS snapshot)
#
# Environment:
#   REMOTE_HOST    SSH host of the Pi            (default: raspberrypi)
#   NAS_DIR        snapshot directory on the Pi  (default: /mnt/nas/personal-memory)
#   ICLOUD_DIR     destination                   (default: ~/Documents/personal-memory-backups)
#   MAX_AGE_HOURS  warn if the latest snapshot is older (default: 3)
set -euo pipefail

REMOTE_HOST=${REMOTE_HOST:-raspberrypi}
NAS_DIR=${NAS_DIR:-/mnt/nas/personal-memory}
ICLOUD_DIR=${ICLOUD_DIR:-$HOME/Documents/personal-memory-backups}
MAX_AGE_HOURS=${MAX_AGE_HOURS:-3}

fail() { printf 'ÉCHEC : %s\n' "$*" >&2; exit 1; }

[[ $(uname -s) == Darwin ]] || fail "à lancer depuis le Mac"
[[ -d $ICLOUD_DIR ]] || fail "dossier de destination absent : $ICLOUD_DIR"

snapshot=${1:-}
if [[ -z $snapshot ]]; then
  list=$(ssh -o ConnectTimeout=10 "$REMOTE_HOST" "ls -1 '$NAS_DIR'") \
    || fail "Pi ou NAS injoignable ($REMOTE_HOST) ; le Mac est-il sur le réseau local ?"
  snapshot=$(printf '%s\n' "$list" | grep -E '^[0-9]{8}T[0-9]{6}Z$' | sort | tail -1) \
    || fail "aucun snapshot dans $NAS_DIR"
  taken=$(date -j -u -f '%Y%m%dT%H%M%SZ' "$snapshot" +%s)
  age_hours=$(( ($(date +%s) - taken) / 3600 ))
  if (( age_hours >= MAX_AGE_HOURS )); then
    printf 'ATTENTION : le dernier snapshot du NAS a %s h ; les sauvegardes horaires semblent arrêtées.\n' "$age_hours" >&2
  fi
fi
[[ $snapshot =~ ^[0-9]{8}T[0-9]{6}Z$ ]] || fail "nom de snapshot invalide : '$snapshot'"

work=$(mktemp -d "${TMPDIR:-/tmp}/icloud-pull.XXXXXX")
partial=""
cleanup() {
  rm -rf "$work"
  [[ -z $partial ]] || rm -f "$partial"
}
trap cleanup EXIT

scp -q -o ConnectTimeout=10 "$REMOTE_HOST:$NAS_DIR/$snapshot/manifest.json" "$work/" \
  || fail "manifeste du snapshot $snapshot introuvable"
expected=$(python3 -I -c 'import json,sys; print(json.load(open(sys.argv[1]))["encrypted_sha256"])' "$work/manifest.json")
checksum() { shasum -a 256 "$1" | cut -d' ' -f1; }

target="$ICLOUD_DIR/memory-$snapshot.sqlite.age"
if [[ -e $target ]]; then
  [[ $(checksum "$target") == "$expected" ]] \
    || fail "$target existe déjà mais diffère du manifeste ; fichier laissé tel quel"
  printf 'OK : déjà présent et conforme : %s\n' "$target"
  exit 0
fi

scp -q -o ConnectTimeout=10 "$REMOTE_HOST:$NAS_DIR/$snapshot/memory.sqlite.age" "$work/" \
  || fail "copie du snapshot $snapshot impossible"
# Checked again in the destination folder before the final rename.
partial="$ICLOUD_DIR/.memory-$snapshot.partial"
cp "$work/memory.sqlite.age" "$partial"
chmod 600 "$partial"
[[ $(checksum "$partial") == "$expected" ]] || fail "somme SHA-256 différente du manifeste ; copie abandonnée"
mv -n "$partial" "$target"

printf 'OK : %s copié et vérifié (%s)\n' "$target" "$(du -h "$target" | cut -f1 | tr -d ' ')"
