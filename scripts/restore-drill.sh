#!/usr/bin/env bash
# Monthly restore drill, run from the Mac.
#
# Fetches an encrypted snapshot from the NAS through the Pi, decrypts it with
# the private age key read from 1Password (never written to disk), checks the
# SQLite database against its manifest, then starts the production image on the
# copy without network and waits for readiness. Everything is deleted on exit.
#
# Usage: scripts/restore-drill.sh [SNAPSHOT]   (default: latest NAS snapshot)
#
# Environment:
#   REMOTE_HOST       SSH host of the Pi          (default: raspberrypi)
#   REMOTE_DIR        deployment directory        (default: /opt/personal-memory)
#   NAS_DIR           snapshot directory on the Pi (default: /mnt/nas/personal-memory)
#   AGE_IDENTITY_REF  1Password reference of the private key
#   DRILL_IMAGE       image to start (default: MEMORY_IMAGE of the Pi's .env)
set -euo pipefail

REMOTE_HOST=${REMOTE_HOST:-raspberrypi}
REMOTE_DIR=${REMOTE_DIR:-/opt/personal-memory}
NAS_DIR=${NAS_DIR:-/mnt/nas/personal-memory}
AGE_IDENTITY_REF=${AGE_IDENTITY_REF:?Définir la référence 1Password de la clé privée age (op://coffre/élément/champ)}

step() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nÉCHEC : %s\n' "$*" >&2; exit 1; }

for tool in ssh scp op age age-keygen docker python3 shasum; do
  command -v "$tool" >/dev/null || fail "outil manquant : $tool"
done
[[ $(uname -s) == Darwin ]] || fail "à lancer depuis le Mac"

work=$(mktemp -d "${TMPDIR:-/tmp}/restore-drill.XXXXXX")
container=""
cleanup() {
  [[ -n $container ]] && docker rm -f "$container" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT
chmod 700 "$work"
mkdir -m 777 "$work/data"   # writable by the image's user 1000:1000

step "Choix du snapshot"
snapshot=${1:-$(ssh "$REMOTE_HOST" "ls -1 '$NAS_DIR' | grep -E '^[0-9]{8}T[0-9]{6}Z\$' | tail -1")}
[[ $snapshot =~ ^[0-9]{8}T[0-9]{6}Z$ ]] || fail "nom de snapshot invalide : '$snapshot'"
echo "$snapshot"

step "Copie depuis le NAS"
scp -q "$REMOTE_HOST:$NAS_DIR/$snapshot/manifest.json" "$REMOTE_HOST:$NAS_DIR/$snapshot/memory.sqlite.age" "$work/"
field() { python3 -I -c 'import json,sys; print(json.load(open(sys.argv[1]))[sys.argv[2]])' "$work/manifest.json" "$1"; }

step "Somme du fichier chiffré"
[[ $(shasum -a 256 "$work/memory.sqlite.age" | cut -d' ' -f1) == "$(field encrypted_sha256)" ]] \
  || fail "somme SHA-256 du fichier chiffré différente du manifeste"
echo ok

step "Clé privée 1Password (Touch ID)"
[[ $(op read "$AGE_IDENTITY_REF" | age-keygen -y) == "$(field recipient)" ]] \
  || fail "la clé 1Password ne correspond pas au destinataire du snapshot"
recipient=$(field recipient)
echo "correspond au destinataire ${recipient:0:20}…"

step "Déchiffrement"
age -d -i <(op read "$AGE_IDENTITY_REF") -o "$work/data/memory.sqlite" "$work/memory.sqlite.age" 2> >(grep -v 'pq-warning\|quantum' >&2)
[[ $(shasum -a 256 "$work/data/memory.sqlite" | cut -d' ' -f1) == "$(field sqlite_sha256)" ]] \
  || fail "somme SHA-256 de la base déchiffrée différente du manifeste"
echo ok

step "Contrôles SQLite"
python3 -I - "$work/data/memory.sqlite" "$work/manifest.json" <<'PY' || fail "contrôles SQLite"
import json, sqlite3, sys
db, manifest = sys.argv[1], json.load(open(sys.argv[2]))
conn = sqlite3.connect(db)
problems = []
if conn.execute('PRAGMA integrity_check').fetchall() != [('ok',)]:
    problems.append('integrity_check')
if conn.execute('PRAGMA foreign_key_check').fetchall():
    problems.append('foreign_key_check')
for table, expected in manifest['table_counts'].items():
    actual = conn.execute('SELECT count(*) FROM "%s"' % table.replace('"', '""')).fetchone()[0]
    if actual != expected:
        problems.append(f'{table}: {actual} lignes, {expected} attendues')
try:
    conn.execute("INSERT INTO memory_fts(memory_fts) VALUES('integrity-check')")
except sqlite3.DatabaseError as error:
    problems.append(f'FTS5 integrity-check: {error}')
conn.rollback()
conn.close()
if problems:
    print('\n'.join(problems), file=sys.stderr)
    sys.exit(1)
counts = manifest['table_counts']
print(f"ok : {counts.get('memories')} souvenirs, {counts.get('entities')} entités, "
      f"{counts.get('graph_assertions')} assertions, {len(counts)} tables conformes")
PY

step "Démarrage de l'image de production sur la copie"
image=${DRILL_IMAGE:-$(ssh "$REMOTE_HOST" "grep -E '^MEMORY_IMAGE=' '$REMOTE_DIR/.env' | cut -d= -f2-")}
[[ $image == *@sha256:* ]] || fail "référence d'image invalide : '$image'"
echo "$image"
docker image inspect "$image" >/dev/null 2>&1 || docker pull -q "$image" >/dev/null
container=$(docker run -d --network none --read-only --cap-drop ALL --security-opt no-new-privileges \
  --memory 256m --pids-limit 64 -v "$work/data:/data" \
  -e MEMORY_MCP_RESOURCE_URL=https://restore-drill.invalid/mcp \
  -e MEMORY_OAUTH_ISSUER=https://restore-drill.invalid/ \
  -e MEMORY_ALLOWED_SUBJECT=restore-drill \
  "$image")
for _ in $(seq 60); do
  if docker exec "$container" /memory healthcheck 2>/dev/null; then ready=1; break; fi
  [[ $(docker inspect -f '{{.State.Running}}' "$container") == true ]] || break
  sleep 1
done
if [[ -z ${ready:-} ]]; then
  docker logs "$container" 2>&1 | tail -20 >&2
  fail "le serveur n'est pas devenu prêt sur la copie restaurée"
fi
echo "prêt (/health/ready = 200)"

printf '\nOK : le snapshot %s est restaurable.\n' "$snapshot"
