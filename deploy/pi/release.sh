#!/usr/bin/env bash
# Run from the selected private deployment with a verified backup and migrated DB.
set -euo pipefail
cd "$(dirname "$0")"
source ./names.sh
: "${IMAGE:?tested image}" "${REVISION:?full git commit}" "${EXPECTED_ID:?image sha256}"
[[ $REVISION =~ ^[0-9a-f]{40}$ && $EXPECTED_ID =~ ^sha256:[0-9a-f]{64}$ ]]
[[ $(docker image inspect --format '{{.Id}} {{.Architecture}} {{index .Config.Labels "org.opencontainers.image.revision"}}' "$IMAGE") == "$EXPECTED_ID arm64 $REVISION" ]]
candidate_image=$IMAGE
readonly candidate_image
verify_config() {
  local file=$1
  local images
  images=$(env -u IMAGE docker compose --env-file "$file" config --images)
  grep -Fxq -- "$candidate_image" <<< "$images"
}
case "${1:-}" in
  inspect)
    docker compose config --quiet
    docker image inspect --format '{{.Id}} {{.Architecture}} {{.Config.User}}' "$IMAGE"
    ;;
  activate)
    [[ -s .env && ! -L .env && -d ${PI_ROOT:?}/postgres && -s $PI_ROOT/postgres/PG_VERSION ]]
    [[ $IMAGE =~ ^[A-Za-z0-9./:_-]+$ ]]
    bash health.sh
    prev=$(docker compose ps -q core)
    [[ -n $prev ]]
    previous_id=$(docker inspect --format '{{.Image}}' "$prev")
    [[ $(grep -c '^IMAGE=' .env) == 1 ]]
    umask 077
    tmp=$(mktemp ./.env.candidate.XXXXXX)
    trap 'rm -f -- "$tmp"' EXIT
    sed "s|^IMAGE=.*|IMAGE=$IMAGE|" .env >"$tmp"
    verify_config "$tmp"
    printf 'previous=%s candidate=%s revision=%s\n' "$previous_id" "$EXPECTED_ID" "$REVISION"
    env -u IMAGE docker compose --env-file "$tmp" up -d --wait --no-deps --pull never core
    cid=$(docker compose ps -q core)
    [[ $(docker inspect --format '{{.Image}} {{.State.Health.Status}} {{.HostConfig.ReadonlyRootfs}} {{.HostConfig.NetworkMode}}' "$cid") == "$EXPECTED_ID healthy true host" ]]
    docker exec "$cid" /core healthcheck
    mv -- "$tmp" .env
    verify_config .env
    grep -Fxq -- "IMAGE=$candidate_image" .env
    printf 'healthy=%s revision=%s\n' "$cid" "$REVISION"
    ;;
  *) echo "Use inspect or activate" >&2; exit 2 ;;
esac
