#!/usr/bin/env bash
# No network or Docker daemon. Exercise the real activation script under -u.
set -euo pipefail
cd "$(dirname "$0")"
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
cp release.sh names.sh "$tmp"
cd "$tmp"
export PI_ROOT=$PWD/root COMPOSE_PROJECT_NAME=test PATH=$PWD:$PATH
export IMAGE=wumode:pinned REVISION=$(printf 'a%.0s' {1..40}) EXPECTED_ID=sha256:$(printf 'd%.0s' {1..64})
mkdir -p root/postgres
echo 16 >root/postgres/PG_VERSION
printf 'OTHER=keep\nIMAGE=wumode:old\n' >.env
echo 'exit 0' >health.sh
cat >docker <<'END'
#!/usr/bin/env bash
set -eu
case "$*" in
 "image inspect"*) echo "$EXPECTED_ID arm64 $REVISION";;
 "compose ps"*) echo core;;
 "compose --env-file "*)
   [[ -z ${IMAGE+x} ]]
   grep -Fxq 'IMAGE=wumode:pinned' "$3"
   case "$4" in
     config) echo "${FAKE_IMAGE:-wumode:pinned}";;
     up) touch activated;;
   esac;;
 "inspect "*NetworkMode*) echo "$EXPECTED_ID healthy true host";;
 "inspect "*) echo old;;
 "exec "*) exit 0;;
 *) exit 20;;
esac
END
chmod +x docker
if FAKE_IMAGE=wrong bash release.sh activate;then exit 1;fi
[[ ! -e activated ]]
grep -Fxq 'IMAGE=wumode:old' .env
bash release.sh activate
[[ -e activated ]]
grep -Fxq 'OTHER=keep' .env
grep -Fxq 'IMAGE=wumode:pinned' .env
