#!/usr/bin/env bash
set -euo pipefail
usage() { printf 'Usage: %s [--publish-only | --prepare-only | --dry-run]\n' "$0"; }
mode=update
case "${1:-}" in
  '') ;;
  --publish-only) mode=publish ;;
  --prepare-only|--transfer-only) mode=prepare ;;
  --dry-run) mode=dry ;;
  --help|-h) usage; exit 0 ;;
  *) usage >&2; exit 2 ;;
esac
[[ $# -le 1 ]] || { usage >&2; exit 2; }
source_dir=$(cd "$(dirname "$0")/.." && pwd)
remote_host=${REMOTE_HOST:-raspberrypi}
remote_dir=${REMOTE_DIR:-/opt/personal-memory}
repository=${IMAGE_REPOSITORY:?Définir IMAGE_REPOSITORY, par exemple ghcr.io/mon-compte/personal-memory}
[[ "$repository" =~ ^ghcr\.io/[a-z0-9][a-z0-9._-]*/personal-memory$ ]] || { echo 'IMAGE_REPOSITORY doit être ghcr.io/<compte>/personal-memory' >&2; exit 2; }
source_url=https://github.com/${repository#ghcr.io/}
revision=$(git -C "$source_dir" rev-parse HEAD)
version=$(git -C "$source_dir" show "$revision:internal/buildinfo/buildinfo.go" | sed -nE 's/^const Version = "([0-9]+\.[0-9]+\.[0-9]+)"$/\1/p')
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo 'Version applicative introuvable dans le commit.' >&2; exit 1; }
build_date=$(date -u +%Y-%m-%dT%H:%M:%SZ)
image=${IMAGE_TAG:-$repository:$version-${revision:0:12}-$(date -u +%Y%m%dT%H%M%SZ)}
[[ "$remote_host" =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.@-]*$ ]] || { echo 'Hôte SSH invalide' >&2; exit 2; }
[[ "$remote_dir" =~ ^/[a-zA-Z0-9_./-]+$ && "$remote_dir" != *..* ]] || { echo 'Dossier distant invalide' >&2; exit 2; }
[[ "${image%:*}" == "$repository" && "${image##*:}" =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$ ]] || { echo 'IMAGE_TAG doit être $IMAGE_REPOSITORY:<version>' >&2; exit 2; }
printf 'Cible : %s:%s\nImage : %s (linux/arm64)\n' "$remote_host" "$remote_dir" "$image"
if [[ "$mode" == dry ]]; then
  echo 'Plan : scans, tests web et build ARM64, publication GHCR, sauvegarde Pi/NAS et essai SQLite isolé, puis bascule et vérification HTTPS.'
  exit 0
fi
[[ "$(uname -s)" == Darwin ]] || { echo 'Construire depuis le Mac ; ce script refuse une construction sur le Pi.' >&2; exit 1; }
if [[ "$mode" == update ]]; then
  # Public key only: the private recovery key stays in 1Password (see restore-drill.sh).
  recipient=${AGE_RECIPIENT:?Définir AGE_RECIPIENT, la clé publique age des sauvegardes (age1…)}
  [[ "$recipient" =~ ^age1[a-z0-9]+$ ]] || { echo 'AGE_RECIPIENT doit être une clé publique age (age1…).' >&2; exit 2; }
fi
commands=(docker python3 gitleaks trivy npm go)
case "$mode" in
  update) commands+=(ssh) ;;
  prepare) commands+=(ssh scp) ;;
esac
for command in "${commands[@]}"; do
  command -v "$command" >/dev/null || { printf 'Commande manquante : %s\n' "$command" >&2; exit 1; }
done
status=$(git -C "$source_dir" status --porcelain --untracked-files=normal)
[[ -z "$status" ]] || { echo 'Utiliser un checkout propre du commit à livrer.' >&2; exit 1; }
case "${DOCKER_HOST:-unix://}" in unix://*) ;; *) echo 'DOCKER_HOST doit utiliser un socket local au Mac.' >&2; exit 1 ;; esac
context=$(docker context show)
endpoint=$(docker context inspect "$context" --format '{{.Endpoints.docker.Host}}')
case "$endpoint" in unix://*) ;; *) echo 'Le contexte Docker doit utiliser le moteur local du Mac.' >&2; exit 1 ;; esac
if [[ "$mode" == prepare ]]; then
  ssh "$remote_host" "test -f '$remote_dir/.env' && docker compose version >/dev/null"
fi
work=$(mktemp -d "${TMPDIR:-/tmp}/personal-memory-build-XXXXXX")
stage=''
candidate=''
handoff_pid=''
cleanup() {
  if [[ -n "$handoff_pid" ]]; then wait "$handoff_pid" || true; fi
  if [[ -n "$candidate" ]]; then docker --context "$context" image rm "$candidate" >/dev/null 2>&1 || true; fi
  rm -rf "$work"
  if [[ -n "$stage" ]]; then ssh "$remote_host" "rm -rf '$stage'" >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT
snapshot="$work/source"
mkdir "$snapshot"
git -C "$source_dir" archive "$revision" | tar -xf - -C "$snapshot"
if [[ "$mode" == update ]]; then
  ssh_args=(-o BatchMode=yes -o ConnectTimeout=8 "$remote_host")
  handoff="$work/handoff"
  mkdir "$handoff"
  cp "$snapshot/scripts/deploy-from-pi.py" "$handoff/"
  (
    python3 "$snapshot/scripts/deploy-from-pi.py" --write-ghcr-manifest "$revision" > "$handoff/release.json"
    previous=$(ssh "${ssh_args[@]}" "set -eu; cd '$remote_dir'; test -f .env; container=\$(timeout 20 docker compose ps -q mcp); test -n \"\$container\"; timeout 10 docker inspect --format '{{.Id}}' \"\$container\"")
    [[ "$previous" =~ ^[a-f0-9]{64}$ ]] || { echo 'Conteneur MCP actif introuvable sur le Pi.' >&2; exit 1; }
    printf '%s\n' "$previous" > "$work/previous-container"
  ) &
  handoff_pid=$!
fi
(cd "$snapshot" && gitleaks dir --config .gitleaks.toml --redact=100 --no-banner "$snapshot")
# Tests de l’interface sur le commit extrait, après Gitleaks : node_modules n’est pas scanné.
# Le build Docker exécute ensuite la suite Go ; .dockerignore exclut les artefacts Node.
echo 'Tests de l’interface web'
(cd "$snapshot" && npm ci --ignore-scripts --no-audit --no-fund && npm run test:web:browsers && CI=1 npm run test:web)
echo 'Construction locale de l’image ARM64'
candidate="personal-memory:${work##*/}"
docker --context "$context" buildx build --builder "$context" --platform linux/arm64 \
  --load --tag "$candidate" --build-arg RELEASE_SECURITY=true \
  --build-arg "VCS_REF=$revision" --build-arg VCS_MODIFIED=false --build-arg "BUILD_DATE=$build_date" \
  --label "org.opencontainers.image.source=$source_url" \
  --label "org.opencontainers.image.revision=$revision" --label "org.opencontainers.image.created=$build_date" "$snapshot"
read -r image_id platform < <(docker --context "$context" image inspect "$candidate" --format '{{.Id}} {{.Os}}/{{.Architecture}}')
[[ "$platform" == linux/arm64 ]] || { echo 'Image candidate non ARM64.' >&2; exit 1; }
(cd "$snapshot" && python3 scripts/check-release-image.py "$endpoint" "$image_id")
if [[ -n "$handoff_pid" ]]; then
  wait "$handoff_pid"
  handoff_pid=''
fi
docker --context "$context" image tag "$image_id" "$image"
docker --context "$context" image push --platform linux/arm64 "$image" | tee "$work/push.log"
digest=$(sed -nE 's/^.*: digest: (sha256:[a-f0-9]{64}) size: [0-9]+$/\1/p' "$work/push.log")
[[ "$digest" =~ ^sha256:[a-f0-9]{64}$ ]] || { echo 'Empreinte GHCR absente ou invalide : livraison arrêtée.' >&2; exit 1; }
immutable="$repository@$digest"
docker --context "$context" buildx imagetools inspect --raw "$immutable" | python3 -c '
import json, sys
if json.load(sys.stdin).get("config", {}).get("digest") != sys.argv[1]:
    sys.exit("L’image GHCR ne correspond pas à l’image scannée.")
' "$image_id"
printf 'Image publiée : %s\nRéférence immuable : %s\n' "$image" "$immutable"
[[ "$mode" != publish ]] || exit 0
if [[ "$mode" == update ]]; then
  previous=$(cat "$work/previous-container")
  nas_args=''
  for pair in "--nas-mount ${NAS_MOUNT:-}" "--nas-source ${NAS_SOURCE:-}" "--nas-dir ${NAS_RELEASE_DIR:-}"; do
    value=${pair#* }
    [[ -z "$value" ]] && continue
    [[ "$value" =~ ^[a-zA-Z0-9_./:-]+$ ]] || { echo 'Valeur NAS invalide.' >&2; exit 2; }
    nas_args+=" ${pair%% *} '$value'"
  done
  # Only the coordinator and hashes cross SSH; the Pi pulls the scanned image by digest.
  COPYFILE_DISABLE=1 tar --format=ustar -C "$handoff" -cf - deploy-from-pi.py release.json | \
    ssh "${ssh_args[@]}" "set -eu
umask 077
handoff=\$(mktemp -d /tmp/personal-memory-ghcr-XXXXXX)
trap 'rm -rf -- \"\$handoff\"' EXIT
cd \"\$handoff\"
tar -xf -
python3 deploy-from-pi.py --deploy-dir '$remote_dir' --ghcr-manifest release.json --ghcr-image '$immutable' --scanned-config-digest '$image_id' --expected-container '$previous' --expected-age-recipient '$recipient'$nas_args"
  exit 0
fi
# Pi downloads the exact published content. No image archive or build crosses SSH.
ssh "$remote_host" "docker pull --platform linux/arm64 '$immutable' && test \"\$(docker image inspect '$immutable' --format '{{.Os}}/{{.Architecture}}')\" = linux/arm64"
# Runtime files only; credentials and personal data stay outside the repository.
stage=$(ssh "$remote_host" "mktemp -d '$remote_dir/.release-XXXXXX'")
[[ "$stage" == "$remote_dir"/.release-* && "$stage" =~ ^/[a-zA-Z0-9_./-]+$ ]] || { echo 'Dossier de transfert invalide' >&2; exit 1; }
scp "$snapshot/deploy/compose.yaml" "$snapshot/ops/update.sh" "$snapshot/ops/backup.sh" "$remote_host:$stage/"
ssh "$remote_host" "mkdir -p '$remote_dir/ops' && chmod 755 '$stage/update.sh' '$stage/backup.sh' && mv '$stage/update.sh' '$remote_dir/ops/update.sh' && mv '$stage/backup.sh' '$remote_dir/backup.sh' && mv '$stage/compose.yaml' '$remote_dir/compose.yaml'"
printf 'Image téléchargée par le Pi : %s. Aucun service démarré ou mis à jour.\n' "$immutable"
