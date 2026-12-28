#!/usr/bin/env bash
# Install outside the checkout beside a private driver.conf. No remote names
# or ssh options come from a release request. stdout is a single receipt.
set -euo pipefail
umask 077
here=$(cd "$(dirname "$0")" && pwd)
source "$here/driver.conf"
phase=$1 revision=$2 image=$3 digest=$4
[[ $5 == "${ENVIRONMENT:?}" && $revision =~ ^[0-9a-f]{40}$ && $image =~ ^wumode:[a-zA-Z0-9_.-]+$ ]]
[[ ${HOST:?} =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.@-]*$ && ${DEPLOY_DIR:?} =~ ^/[a-zA-Z0-9_./-]+$ ]]
[[ ${PI_ROOT:?} =~ ^/[a-zA-Z0-9_./-]+$ && ${RESOURCE_URL:?} =~ ^https://[a-zA-Z0-9./:_-]+$ ]]
archive="$here/$revision.tar"
remote() {
  ssh -o BatchMode=yes -o StrictHostKeyChecking=yes "$HOST" "cd $DEPLOY_DIR && export PI_ROOT=$PI_ROOT && $1"
}
case "$phase" in
  preflight|probe)
    remote "bash -se -- $RESOURCE_URL" <<'PROBE'
set -euo pipefail
source ./names.sh
cid=$(env -u IMAGE docker compose ps -q core)
[[ -n $cid ]]
read -r sha id health < <(docker inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}} {{.Image}} {{.State.Health.Status}}' "$cid")
[[ $sha =~ ^[0-9a-f]{40}$ && $id =~ ^sha256:[0-9a-f]{64}$ && $health == healthy ]]
docker exec "$cid" /core healthcheck >/dev/null
curl -fsS --max-time 10 "$1" | grep -i '<html' >/dev/null
tag=$(sed -n 's/^IMAGE=//p' .env)
[[ $(docker image inspect --format '{{.Id}}' "$tag") == "$id" ]]
env -u IMAGE docker compose config --images | grep -Fx -- "$tag" >/dev/null
printf '{"SHA":"%s","Digest":"%s","Healthy":true,"Resource":true,"Persisted":true}\n' "$sha" "$id"
PROBE
    exit ;;
  build)
    [[ ! -e $archive && ! -e $archive.id ]]
    export ARCHIVE="$archive" IMAGE="$image"
    sh deploy/pi/build.sh sh -ec 'docker save -o "$ARCHIVE" "$IMAGE"; printf "%s" "$EXPECTED_ID" >"$ARCHIVE.id"' >/dev/null
    id=$(cat "$archive.id")
    [[ $id =~ ^sha256:[0-9a-f]{64}$ ]]
    printf '{"Digest":"%s"}\n' "$id"
    exit ;;
  test) npm run check >/dev/null ;;
  backup) remote 'bash health.sh' >/dev/null ;;
  transfer)
    remote "if docker image inspect $image >/dev/null 2>&1; then exit 1; fi"
    [[ $digest =~ ^sha256:[0-9a-f]{64}$ && $(cat "$archive.id") == "$digest" ]]
    remote "docker load && IMAGE=$image REVISION=$revision EXPECTED_ID=$digest bash release.sh inspect" <"$archive" >/dev/null ;;
  activate)
    [[ $digest =~ ^sha256:[0-9a-f]{64}$ ]]
    remote "IMAGE=$image REVISION=$revision EXPECTED_ID=$digest bash release.sh activate" >/dev/null ;;
  *) exit 2 ;;
esac
printf '{}\n'
