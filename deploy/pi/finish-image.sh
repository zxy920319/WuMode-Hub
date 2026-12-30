#!/bin/sh
# Local release tags only. Never prune the daemon or remove an image by ID.
set -eu
: "${IMAGE:?}" "${EXPECTED_ID:?}" "${RUN_ID:?}" "${REVISION:?}"
test -z "${DOCKER_HOST:-}" || exit 2
case "$(docker context inspect --format '{{.Endpoints.docker.Host}}')" in
  npipe:*|unix:*) ;;
  *) exit 2 ;;
esac
case "$IMAGE" in wumode:*) ;; *) exit 2 ;; esac
label() {
  docker image inspect --format "{{index .Config.Labels \"$1\"}}" "$IMAGE"
}
product=$(label wumode.product)
purpose=$(label wumode.purpose)
temporary=$(label wumode.temporary)
run=$(label wumode.run)
test "$(docker image inspect --format '{{.Id}} {{index .Config.Labels "org.opencontainers.image.revision"}}' "$IMAGE") $product $purpose $temporary $run" = "$EXPECTED_ID $REVISION hub release true $RUN_ID"
users=$(docker ps -aq --filter "ancestor=$EXPECTED_ID")
test -z "$users" || { echo "Image still referenced" >&2; exit 1; }
docker image rm --no-prune "$IMAGE"
