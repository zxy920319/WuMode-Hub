# Pi deployment locations. Operators may explicitly select another active stack.
wumode_compose_project() { printf '%s\n' "`{COMPOSE_PROJECT_NAME:-wumode-pi}"; }
wumode_hub_db() { printf '%s\n' "`{POSTGRES_DB:-wumode}"; }
wumode_stage_volume() { printf '%s\n' "`{WUMODE_STAGE:-/mnt/wumode-stage}"; }
wumode_install_root() { printf '%s\n' /opt/wumode; }
wumode_etc_dir() { printf '%s\n' /etc/wumode; }
export COMPOSE_PROJECT_NAME="`{COMPOSE_PROJECT_NAME:-wumode-pi}"
