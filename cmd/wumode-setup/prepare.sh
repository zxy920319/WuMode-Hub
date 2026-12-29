#!/bin/sh
# Runs offline in the pinned PostgreSQL image. Neither volume is a host path.
set -eu
umask 077
db=/var/lib/postgresql/data
exec 9<"$db"
flock -n 9 || exit 1
mounts="$db /keys"
if [ "${3:-false}" = true ]; then mounts="$mounts /memory"; fi
if [ "${4:-false}" = true ]; then mounts="$mounts /files"; fi
for mount in $mounts; do
  if [ ! -e "$mount/instance" ]; then
    [ "$2" = new ] || exit 1
    [ -z "$(ls -A "$mount" | grep -v '^\.instance-new$')" ] || exit 1
    printf '%s\n' "$1" > "$mount/.instance-new"
    mv "$mount/.instance-new" "$mount/instance"
  fi
  [ -f "$mount/instance" ] && [ ! -L "$mount/instance" ] && [ "$(cat "$mount/instance")" = "$1" ] || exit 1
done
if [ "${3:-false}" = true ] && [ "$2" = new ]; then
  chmod 0700 /memory
  chown 65534:65534 /memory
fi

if [ "${4:-false}" = true ]; then
  marker=/files/.wumode-volume
  if [ "$2" = new ]; then
    chmod 0700 /files
    chown 65534:65534 /files
    if [ ! -e "$marker" ]; then
      [ ! -L "$marker" ] && [ ! -e /files/projects ] || exit 1
      stage=$(mktemp /files/.new.XXXXXXXX)
      printf '%s\n' "local-$1" > "$stage"
      chown 65534:65534 "$stage"
      mv "$stage" "$marker"
    fi
  fi
  [ -f "$marker" ] && [ ! -L "$marker" ] && [ "$(cat "$marker")" = "local-$1" ] || exit 1
fi

# Stage a complete pair. Never repair a live generation by replacing one key.
if [ ! -e /keys/device ]; then
  [ "$2" = new ] || exit 1
  stage=$(mktemp -d /keys/new.XXXXXXXX)
  for key in verifier signing; do
    head -c 32 /dev/urandom > "$stage/$key.key"
    chmod 0400 "$stage/$key.key"
  done
  chown -R nobody:nobody "$stage"
  mv "$stage" /keys/device
fi
# Exit 42 identifies unsafe device key metadata. Keep I/O failures separate.
metadata=$(stat -c '%u:%a:%F' /keys/device)
[ "$metadata" = '65534:700:directory' ] || exit 42
[ "$(ls -A /keys/device | wc -l)" = 2 ]
for key in verifier signing; do
  file="/keys/device/$key.key"
  metadata=$(stat -c '%u:%a:%h:%s:%F' "$file")
  [ "$metadata" = '65534:400:1:32:regular file' ] || exit 42
  if head -c 32 /dev/zero | cmp -s - "$file"; then exit 1; fi
done
if cmp -s /keys/device/verifier.key /keys/device/signing.key; then exit 1; fi

if [ ! -e "$db/cluster" ]; then
  [ "$2" = new ] || exit 1
  stage=$(mktemp -d "$db/new.XXXXXXXX")
  chown postgres:postgres "$stage"
  gosu postgres initdb -D "$stage" --auth-local=peer --auth-host=scram-sha-256 --encoding=UTF8 --locale=C >/dev/null
  mv "$stage" "$db/cluster"
fi
[ "$(stat -c '%u:%a:%F' "$db/cluster")" = "$(id -u postgres):700:directory" ]
[ "$(cat "$db/cluster/PG_VERSION")" = 17 ]
sync
