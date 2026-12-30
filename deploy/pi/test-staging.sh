#!/usr/bin/env bash
# Disposable container only. Simulate the mount, capacity, Docker CLI and NAS.
set -euo pipefail
[[ -f /.dockerenv && $PWD == /drill ]]
umask 077
mkdir -m 700 /mnt/wumode-stage
root=$(mktemp -d)
export PI_ROOT=$root/pi RESTIC_PASSWORD_FILE=$root/key WEBDAV_CONFIG=$root/webdav
export WEBDAV_DIR=https://fixture.invalid/wumode/ DB_CONTAINER=fixture
export COMPOSE_PROJECT_NAME=wumode-pi
mkdir -p "$PI_ROOT"/{config,secrets,attachments,tls,admin}
head -c 32 /dev/urandom > "$RESTIC_PASSWORD_FILE"
touch "$WEBDAV_CONFIG"
head -c 2097152 /dev/urandom > "$PI_ROOT/attachments/random"
echo previous > "$PI_ROOT/last-backup"
export PGUSER=postgres PGHOST=/tmp
mkdir /tmp/pg
chown postgres /tmp/pg
su-exec postgres initdb -D /tmp/pg -A trust >/dev/null
su-exec postgres pg_ctl -D /tmp/pg -o "-k /tmp -c listen_addresses=''" -l /tmp/pg/log start
createdb wumode
psql -d wumode -c "CREATE TABLE sample AS SELECT 42 AS id, md5('document') AS hash, 'request-key' AS receipt, 'pending' AS delivery"
findmnt() { echo /dev/fixture; }
lsblk() { echo "${TYPE:-crypt}"; }
df() { echo "device 0 0 ${FREE:-2000000}"; }
docker() {
  shift 4
  if [[ $1 == pg_dump ]]; then touch /tmp/dumped; fi
  "$@"
}
curl() {
  [[ -z ${FAIL_UPLOAD:-} ]] || return 22
  while (( $# )); do
    if [[ $1 == -T ]]; then cp "$2" /tmp/archive; echo 201; return; fi
    shift
  done
  cat /tmp/archive
}
export -f findmnt lsblk df docker curl
if TYPE=part bash daily.sh; then exit 1; fi
mkdir -m 700 /mnt/wumode-stage/wumode-work
touch /mnt/wumode-stage/wumode-work/residue
if bash daily.sh; then exit 1; fi
[[ -f /mnt/wumode-stage/wumode-work/residue ]]
touch /mnt/wumode-stage/wumode-work/.wumode-scratch
if FREE=262145 bash daily.sh; then exit 1; fi
[[ ! -e /tmp/dumped && $(cat "$PI_ROOT/last-backup") == previous ]]
if FAIL_UPLOAD=1 bash daily.sh; then exit 1; fi
[[ -e /tmp/dumped && $(cat "$PI_ROOT/last-backup") == previous ]]
bash daily.sh
[[ $(cat "$PI_ROOT/last-backup") =~ ^[0-9]+$ ]]
if FREE=1 bash recovery.sh unpack /tmp/archive "$root/restore"; then exit 1; fi
[[ ! -e $root/restore ]]
bash recovery.sh unpack /tmp/archive "$root/restore"
cmp "$PI_ROOT/attachments/random" "$root/restore/attachments/random"
createdb restored
pg_restore --exit-on-error -d restored "$root/restore/database.dump"
[[ $(psql -XAt -d restored -c "SELECT count(*) FROM sample WHERE id=42 AND hash=md5('document') AND receipt='request-key' AND delivery='pending'") == 1 ]]
[[ -z $(ls -A /mnt/wumode-stage) ]]
echo "Backup drill passed"
