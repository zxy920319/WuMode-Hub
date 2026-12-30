#!/bin/sh
# Private operator tool for the Hub database. Use only a trusted local dump
# from this installation. A digest pins the preview, it cannot establish trust.
# Keep dumps inside encrypted storage. Use recovery.sh for Pi files, keys and TLS.
# Vault workstation state stays on the workstation. Never start a restored
# service with the original credentials or network access during a drill.
# export /private/hub.dump [schema]   (PGDATABASE selects the source)
# preview /private/hub.dump
# import /private/hub.dump SHA256 wumode_review_NAME
set -eu
umask 077
file=$2
case "$file" in /*) ;; *) exit 2;; esac
digest() { sha256sum "$1" | cut -d ' ' -f1; }
case "$1" in
 export)
  schema=${3:-public}
  case "$schema" in ''|*[!a-z0-9_]*) exit 2;; esac
  : "${PGDATABASE:?select the Hub source database}"
  test ! -e "$file" && test ! -L "$file" || exit 2
  (set -C; pg_dump --format=custom --schema="$schema" --no-owner --no-acl > "$file")
  pg_restore --list "$file" >/dev/null
  digest "$file"
  ;;
 preview)
  pg_restore --list "$file" | awk '/ TABLE DATA /{print $6, $7}'
  pg_restore --file=/dev/null "$file"
  digest "$file"
  ;;
 import)
  case "$4" in wumode_review_?*) ;; *) exit 2;; esac
  case "$4" in *[!a-z0-9_]*) exit 2;; esac
  test "${#4}" -le 63 || exit 2
  copy=$(mktemp)
  trap 'rm -f "$copy"' EXIT
  cp "$file" "$copy"
  test -n "$3" && test "$(digest "$copy")" = "$3" || exit 2
  pg_restore --list "$copy" >/dev/null
  createdb --template=template0 "$4"
  pg_restore --dbname="$4" --single-transaction --exit-on-error --no-owner --no-acl "$copy"
  ;;
 *) exit 2;;
esac
