#!/usr/bin/env bash
set -euo pipefail
umask 077
cd "$(dirname "$0")"
source ./names.sh
: "${WEBDAV_DIR:?dedicated HTTPS folder}" "${WEBDAV_CONFIG:?private curl config}" "${PI_ROOT:?}"
[[ ( $WEBDAV_DIR == https://*/wumode/ ) && $(stat -c '%a' "$WEBDAV_CONFIG") =~ ^[46]00$ ]] || exit 2
exec 9>/run/wumode-backup.lock
flock -n 9
export DB_CONTAINER
DB_CONTAINER=${DB_CONTAINER:-$(docker compose ps -q db)}
test -n "$DB_CONTAINER"
source ./staging.sh
stage="$volume/wumode-upload"
scratch wumode-upload
trap 'rm -rf --one-file-system -- "$stage"' EXIT
name="core-$(date -u +%Y%m%dT%H%M%SZ)-$(cat /proc/sys/kernel/random/uuid).tar"
date -u +%s > "$stage/point"
bash recovery.sh pack "$stage/$name"
echo "archive_KiB=$(size_kib "$stage/$name")"
dav() {
  curl -q --config "$WEBDAV_CONFIG" --silent --show-error --fail --proto '=https' --max-time 1800 "$@" "$WEBDAV_DIR$name"
}
status=$(dav -H 'If-None-Match: *' -T "$stage/$name" -o /dev/null -w '%{http_code}')
[[ $status =~ ^20[014]$ ]]
expected=$(sha256sum < "$stage/$name")
actual=$(dav | sha256sum)
[[ $actual == "$expected" ]]
install -m 600 "$stage/point" "$PI_ROOT/last-backup.new"
mv "$PI_ROOT/last-backup.new" "$PI_ROOT/last-backup"
echo "Verified $name"
