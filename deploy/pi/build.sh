#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
: "${IMAGE:?supply a unique local image tag}"
revision=$(git rev-parse HEAD)
test -z "$(git status --porcelain --untracked-files=normal)" || { echo "Use a clean release checkout" >&2; exit 1; }
case "$IMAGE" in wumode:*) ;; *) echo "Use a wumode: tag" >&2; exit 2 ;; esac
test -z "${DOCKER_HOST:-}" || exit 2
case "$(docker context inspect --format '{{.Endpoints.docker.Host}}')" in npipe:*|unix:*) ;; *) exit 2 ;; esac
docker info >/dev/null
stage=$(mktemp -d)
RUN_ID=${stage##*/}
REVISION=$revision
# Git Bash starts a separate wrapper for each native program.
BUILD_PID=$$
if [ -r /proc/$$/winpid ]; then BUILD_PID=$(cat /proc/$$/winpid); fi
export RUN_ID IMAGE REVISION BUILD_PID
cleanup() {
  result=$?
  trap - EXIT
  trap '' INT TERM HUP
  if [ "${registered:-}" = yes ]; then
    node deploy/pi/build-lifecycle.mjs finish || result=1
  fi
  rm -rf "$stage"
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT TERM HUP
node deploy/pi/build-lifecycle.mjs begin
registered=yes
npm ci
npm run build
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -tags timetzdata -trimpath -o "$stage/core" ./cmd/core
cp -R apps/web/calendar-dist "$stage/calendar-dist"
builder=wumode-hub-builds
if ! docker buildx inspect "$builder" >/dev/null 2>&1; then
    docker buildx create --name "$builder" --driver docker-container --buildkitd-config deploy/pi/buildkitd.toml >/dev/null
fi
docker buildx build --builder "$builder" --load --label wumode.product=hub --label wumode.purpose=release --label wumode.temporary=true --label "wumode.run=$RUN_ID" --label "org.opencontainers.image.revision=$revision" --platform linux/arm64 -t "$IMAGE" -f deploy/pi/Dockerfile "$stage"

id=$(docker image inspect --format '{{.Id}}' "$IMAGE")
test "$(docker image inspect --format '{{.Architecture}} {{.Config.User}}' "$id")" = 'arm64 65534:65534'
candidate=$(docker run --label wumode.product=hub --label wumode.temporary=true --label wumode.purpose=smoke --label "wumode.run=$RUN_ID" --network none --read-only --cap-drop ALL --security-opt no-new-privileges --platform linux/arm64 -d "$id")
sleep 3
test "$(docker inspect --format '{{.State.Running}}' "$candidate")" = true
printf 'IMAGE=%s REVISION=%s EXPECTED_ID=%s RUN_ID=%s\n' "$IMAGE" "$revision" "$id" "$RUN_ID"
docker rm -fv "$candidate" >/dev/null
export EXPECTED_ID="$id"
# An authorized delivery command must finish verification before returning.
if [ "$#" -gt 0 ]; then
  "$@"
fi
