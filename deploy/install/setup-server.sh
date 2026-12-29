#!/usr/bin/env bash
# Run from a verified extraction. Use only a trusted copy of this script.
set +x
set -euo pipefail
umask 077
if [[ $# -lt 3 || $# -gt 4 || (${4:-} != '' && ${4:-} != --notifications) ]]; then
    echo 'Usage: bash setup-server.sh KIT_DIRECTORY INSTANCE_DIRECTORY PRIVATE_IPV4 [--notifications]' >&2
    exit 2
fi
case "$(uname -sm)" in
    'Linux x86_64'|'Linux aarch64') ;;
    *) echo 'Use a supported Linux amd64 or arm64 system.' >&2; exit 1 ;;
esac
if [[ -n ${DOCKER_HOST:-} || -n ${DOCKER_DEFAULT_PLATFORM:-} ]] ||
   ! command -v docker >/dev/null || [[ $(docker context inspect --format '{{.Endpoints.docker.Host}}') != unix://* ]]; then
    echo 'Use a local Docker Engine and a local Unix socket context.' >&2
    exit 1
fi
if ! [[ $(docker compose version --short) =~ ^v?([0-9]+)\. && ${BASH_REMATCH[1]} -ge 2 ]]; then
    echo 'Install Docker Compose v2 or newer.' >&2
    exit 1
fi
setup=$1/wumode-setup
instance=$2
export WUMODE_SERVER_IP=$3
mode=--private
if [[ ${4:-} == --notifications ]]; then mode=--private-messaging; fi
"$setup" --verify
if [[ ! -f $instance/instance.json && ! -f $instance/initializing.json ]]; then
    existing=$(docker volume ls -q --filter label=wumode.install)
    if [[ -n $existing ]]; then
        echo 'Found existing Hub volumes. Use their original instance directory.' >&2
        exit 1
    fi
    mkdir -p -- "$instance"
fi
if [[ -e $instance/local-cert.pem ]]; then
    "$setup" "$mode" "$instance" </dev/null
else
    IFS= read -rs -p 'Initial Owner password (15+ characters): ' owner_password
    printf '\n' >&2
    printf '%s\n' "$owner_password" | "$setup" "$mode" "$instance"
    unset owner_password
fi
