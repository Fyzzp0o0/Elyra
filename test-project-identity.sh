#!/bin/bash
set -euo pipefail
export LANG=en_US.UTF-8

ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

fail() {
  echo "FAIL: $1" >&2
  exit 1
}

load_script() {
  local script_path="$1"
  local temp_file
  temp_file=$(mktemp)
  sed '/^# 执行主函数$/,$d' "$script_path" > "$temp_file"
  source "$temp_file"
  rm -f "$temp_file"
}

test_version_precedence() (
  load_script panel_install.sh
  ELYRA_VERSION=elyra FLYX_VERSION=new FLUX_VERSION=old
  [[ $(resolve_version) == elyra ]]
  unset ELYRA_VERSION
  [[ $(resolve_version) == new ]]
  unset FLYX_VERSION
  [[ $(resolve_version) == old ]]
)

test_panel_service_unit_template() (
  load_script panel_install.sh
  root=$(mktemp -d)
  trap 'rm -rf "$root"' EXIT
  ELYRA_SYSTEMD_DIR="$root"
  PANEL_SERVICE="elyra-panel"
  DEPLOY_DIR="/opt/elyra-panel"
  systemctl() { [[ "$1" == daemon-reload ]]; }
  write_systemd_unit
  unit="$root/elyra-panel.service"
  [[ -f "$unit" ]]
  grep -Fq "ExecStart=/opt/elyra-panel/bin/paneld" "$unit"
  grep -Fq "EnvironmentFile=/opt/elyra-panel/.env" "$unit"
  grep -Fq "Restart=on-failure" "$unit"
  grep -Fq "WantedBy=multi-user.target" "$unit"
)

test_panel_nginx_site() (
  load_script panel_install.sh
  root=$(mktemp -d)
  trap 'rm -rf "$root"' EXIT
  ELYRA_NGINX_DIR="$root"
  DEPLOY_DIR="/opt/elyra-panel"
  write_nginx_site 6365 6366
  conf="$root/elyra-panel"
  [[ -f "$conf" ]]
  grep -Fq "listen 6366" "$conf"
  grep -Fq "root /opt/elyra-panel/web" "$conf"
  grep -Fq "proxy_pass http://127.0.0.1:6365/api/v1/" "$conf"
  grep -Fq "proxy_pass http://127.0.0.1:6365/system-info" "$conf"
  grep -Fq "location = /status" "$conf"
  grep -Fq "client_max_body_size 33m" "$conf"
  grep -Fq 'proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;' "$conf"
)

test_panel_default_repo_points_to_elyra() (
  load_script panel_install.sh
  [[ "$REPO" == "Fyzzp0o0/Elyra" ]] || fail "REPO 应指向 Fyzzp0o0/Elyra,实际: $REPO"
)

for test_fn in   test_version_precedence   test_panel_service_unit_template   test_panel_nginx_site   test_panel_default_repo_points_to_elyra; do
  if $test_fn; then
    echo "PASS: $test_fn"
  else
    echo "FAIL: $test_fn"
    exit 1
  fi
done

echo "所有面板身份/安装器回归测试通过 ✅"
