#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $# -ge 1 && $# -le 2 ]] || { echo 'Usage: ./ops/update.sh ghcr.io/<compte>/personal-memory@sha256:<digest> [image-id]' >&2; exit 2; }
image=$1
# A preverified clone allows schema upgrades while keeping the old volume intact.
release_volume=${RELEASE_SQLITE_VOLUME:-}
release_catalog=${RELEASE_MCP_CATALOG:-}
case "$release_catalog" in
  ''|domain-v1) ;;
  *) echo 'Catalogue MCP invalide' >&2; exit 2 ;;
esac
[[ -z "$release_volume" || "$release_volume" =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$ ]] || { echo 'Nom de volume SQLite invalide' >&2; exit 2; }
registry=false
if [[ "$image" =~ ^ghcr\.io/[a-z0-9][a-z0-9._-]*/personal-memory@sha256:[a-f0-9]{64}$ ]]; then
  registry=true
elif [[ ! "$image" =~ ^personal-memory:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$ ]]; then
  echo 'Référence invalide : utiliser le digest GHCR immuable.' >&2; exit 2
fi
[[ -f .env && -f compose.yaml ]] || { echo 'Exécuter depuis le dossier de déploiement.' >&2; exit 1; }
if [[ -n "${RELEASE_UPDATE_LOCK_FD:-}" ]]; then
  # The local release coordinator keeps this lock through rehearsal, activation
  # and post-deployment checks. Validate the inherited descriptor before use.
  [[ "$RELEASE_UPDATE_LOCK_FD" =~ ^[0-9]+$ && "/proc/self/fd/$RELEASE_UPDATE_LOCK_FD" -ef .update.lock ]] || { echo 'Verrou de livraison hérité invalide.' >&2; exit 1; }
  flock -n "$RELEASE_UPDATE_LOCK_FD" || { echo 'Une mise à jour est déjà en cours.' >&2; exit 1; }
else
  exec 9>.update.lock
  flock -n 9 || { echo 'Une mise à jour est déjà en cours.' >&2; exit 1; }
fi
# Pull explicitly before touching the running service; this updater never builds.
# Local tags also support releases prepared by scripts/deploy-from-pi.sh.
if [[ "$registry" == true ]]; then docker pull --platform linux/arm64 "$image"; fi
actual=$(docker image inspect "$image" --format '{{.Id}}')
[[ -z "${2:-}" || "$actual" == "$2" ]] || { echo 'Image locale différente de l’image attendue' >&2; exit 1; }
[[ "$(docker image inspect "$image" --format '{{.Os}}/{{.Architecture}}')" == linux/arm64 ]] || { echo 'Une image linux/arm64 est requise' >&2; exit 1; }
unset MEMORY_IMAGE MEMORY_SQLITE_VOLUME MEMORY_MCP_CATALOG
if [[ -n "$release_volume" ]]; then
  docker volume inspect "$release_volume" >/dev/null
fi
container=$(docker compose ps -a -q mcp)
if [[ -z "$container" || ( "$(docker inspect "$container" --format '{{.State.Running}}')" != true && -z "$release_volume" ) ]]; then
  printf 'Image prête : %s. La stack mémoire est arrêtée ; première activation séparée après validation de charge et Auth0.\n' "$image"
  exit 0
fi
backend=$(docker inspect "$container" --format '{{range .Config.Env}}{{if eq . "MEMORY_STORE=sqlite"}}sqlite{{end}}{{end}}')
[[ "$backend" == sqlite ]] || { echo 'Changement de moteur détecté : migration explicite requise avant mise à jour.' >&2; exit 1; }
previous=$(docker inspect "$container" --format '{{.Image}}')
candidate=$(mktemp ./.env.release-XXXXXX)
trap 'rm -f "$candidate"' EXIT
awk '!/^[[:space:]]*MEMORY_IMAGE=/' .env > "$candidate"
printf '\nMEMORY_IMAGE=%s\n' "$image" >> "$candidate"
if [[ -n "$release_volume" ]]; then
  # Only the candidate selects the clone; rollback reads the original .env.
  awk '!/^[[:space:]]*MEMORY_SQLITE_VOLUME=/' "$candidate" > "$candidate.volume"
  mv "$candidate.volume" "$candidate"
  printf '\nMEMORY_SQLITE_VOLUME=%s\n' "$release_volume" >> "$candidate"
fi
if [[ -n "$release_catalog" ]]; then
  awk '!/^[[:space:]]*MEMORY_MCP_CATALOG=/' "$candidate" > "$candidate.catalog"
  mv "$candidate.catalog" "$candidate"
  printf '\nMEMORY_MCP_CATALOG=%s\n' "$release_catalog" >> "$candidate"
fi
docker compose --env-file "$candidate" config --quiet
if docker compose --env-file "$candidate" up -d --no-build --pull never --no-deps --wait --wait-timeout 180 mcp; then
  mv "$candidate" .env
  chmod 600 .env
  printf 'MCP healthy : %s. Configuration SQLite enregistrée.\n' "$image"
else
  echo 'Échec de la nouvelle image ; retour à l’image précédente.' >&2
  if MEMORY_IMAGE="$previous" docker compose up -d --no-build --pull never --no-deps --wait --wait-timeout 180 mcp; then
    echo 'Image précédente rétablie ; mise à jour non enregistrée.' >&2
  else
    echo 'Échec du retour arrière : vérifier la santé du MCP.' >&2
  fi
  exit 1
fi
