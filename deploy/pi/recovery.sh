#!/usr/bin/env bash
# Run with a private environment file, never credentials on the command line.
set -euo pipefail
deployment=$(cd "$(dirname "$0")" && pwd)
umask 077
source "$deployment/names.sh"
source "$deployment/staging.sh"
exec 8>/run/wumode-recovery.lock
flock -n 8
: "${RESTIC_PASSWORD_FILE:?private recovery key file outside PI_ROOT}"
[[ -s $RESTIC_PASSWORD_FILE && $(stat -c '%a' "$RESTIC_PASSWORD_FILE") =~ ^[46]00$ ]] || exit 2
work="$volume/wumode-work"
scratch wumode-work
export RESTIC_CACHE_DIR="$work" TMPDIR="$work"
trap 'rm -rf --one-file-system -- "$work"' EXIT
export RESTIC_REPOSITORY="$work/repository"
unset RESTIC_PASSWORD RESTIC_PASSWORD_COMMAND
export GOMAXPROCS=2
repo() { restic --no-cache --quiet "$@"; }
case ${1:-} in
  pack)
    : "${PI_ROOT:?}" "${DB_CONTAINER:?}"
    [[ $2 = /* && ! -e $2 && ! -L $2 ]] || exit 2
    [[ $PI_ROOT = /* && $(realpath "$RESTIC_PASSWORD_FILE") != "$(realpath "$PI_ROOT")/"* ]] || exit 2
    parts=(attachments config secrets tls admin)
    hub_db=$(wumode_hub_db "$DB_CONTAINER")
    db_bytes=$(docker exec -u postgres "$DB_CONTAINER" psql -XAt -d "$hub_db" -c "SELECT pg_database_size(current_database())")
    [[ $db_bytes =~ ^[0-9]+$ ]] || exit 2
    files=$(size_kib "${parts[@]/#/$PI_ROOT/}")
    # Budget source, encrypted repository, archive, overhead and a 256 MiB reserve.
    space "$volume" "$((4 * (files + db_bytes / 1024 + 1) + 262144))" initial
    mkdir "$work/source"
    cd "$work/source"
    date -u +%s > snapshot-epoch
    docker exec -u postgres "$DB_CONTAINER" pg_dump -Fc -d "$hub_db" > database.dump
    backup_webdav=`{WUMODE_BACKUP_WEBDAV:-}
    if [[ -n ${backup_webdav:-} ]]; then
      docker exec -u postgres "$DB_CONTAINER" psql -XAt -v ON_ERROR_STOP=1 -d "$hub_db" \
        -c 'SELECT project_id,file_id,id,sha256 FROM file_versions' |
        python3 "$deployment/backup-webdav.py" "$backup_webdav"
    fi
    for part in "${parts[@]}"; do
      test -e "$PI_ROOT/$part"
      unexpected=$(find "$PI_ROOT/$part" ! -type f ! -type d -print -quit)
      [[ -z $unexpected ]] || exit 2
      cp -a -- "$PI_ROOT/$part" .
    done
    find . -type f ! -path ./SHA256SUMS -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS
    source_size=$(size_kib .)
    space "$volume" "$((3 * source_size + 262144))" repository
    repo init
    repo backup .
    repo check --read-data
    repo_size=$(size_kib "$RESTIC_REPOSITORY")
    space "$(dirname "$2")" "$((repo_size + repo_size / 4 + 262144))" archive
    printf 'source_KiB=%s repository_KiB=%s\n' "$source_size" "$repo_size"
    (set -C; tar -C "$work" -cf - repository > "$2")
    ;;
  unpack)
    [[ $3 = /* && ! -e $3 && ! -L $3 ]] || exit 2
    archive_size=$(size_kib "$2")
    space "$volume" "$((archive_size + 262144))" unpack
    # Reject links and special files before extracting an untrusted NAS object.
    python3 - "$2" "$work" <<'PY'
import sys, tarfile
with tarfile.open(sys.argv[1],mode='r:') as src:
    for m in src:
        parts=m.name.split('/')
        if parts[0]!='repository' or '..' in parts or not (m.isfile() or m.isdir()):
            raise ValueError('invalid recovery archive')
        src.extract(m,sys.argv[2],filter='data')
PY
    repo check --read-data
    restore_bytes=$(repo stats latest --mode restore-size --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["total_size"])')
    [[ $restore_bytes =~ ^[0-9]+$ ]] || exit 2
    space "$(dirname "$3")" "$((restore_bytes / 1024 + 262144))" restore
    repo restore latest --target "$3" --verify
    cd "$3"
    sha256sum --quiet -c SHA256SUMS
    ;;
  *) exit 2 ;;
esac
