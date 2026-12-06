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
  ELYRA_VERSION=elyra
  [[ $(resolve_version) == elyra ]]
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
  grep -Fq "ExecStart=/opt/elyra-panel/bin/Elyra-Panel" "$unit"
  grep -Fq "EnvironmentFile=/opt/elyra-panel/.env" "$unit"
  grep -Fq "Restart=on-failure" "$unit"
  grep -Fq "WantedBy=multi-user.target" "$unit"
)

test_panel_env_has_web_dir_and_no_frontend_port() (
  load_script panel_install.sh
  root=$(mktemp -d)
  trap 'rm -rf "$root"' EXIT
  DEPLOY_DIR="$root"
  write_panel_env sqlite 6365 5.6.1
  grep -Fq "PANEL_WEB_DIR=$root/web" "$root/.env"
  grep -Fq "SERVER_ADDR=:6365" "$root/.env"
  ! grep -Fq "FRONTEND_PORT" "$root/.env" || fail "FRONTEND_PORT 应已移除"
)

test_build_keyword_dsn_passes_special_chars() (
  load_script panel_install.sh
  dsn="$(build_keyword_dsn "Fyzzp0o0" "Fyzzp0o0Fyzzp0o0..@" "Fyzzp0o0_Elyra")"
  grep -Fq "user=Fyzzp0o0" <<<"$dsn"
  grep -Fq "password=Fyzzp0o0Fyzzp0o0..@" <<<"$dsn"
  grep -Fq "dbname=Fyzzp0o0_Elyra" <<<"$dsn"
  grep -Fq "sslmode=disable" <<<"$dsn"
)

test_panel_default_repo_points_to_elyra() (
  load_script panel_install.sh
  [[ "$REPO" == "Fyzzp0o0/Elyra" ]] || fail "REPO 应指向 Fyzzp0o0/Elyra,实际: $REPO"
)

for test_fn in test_version_precedence test_panel_service_unit_template test_panel_env_has_web_dir_and_no_frontend_port test_build_keyword_dsn_passes_special_chars test_panel_default_repo_points_to_elyra; do
  if $test_fn; then
    echo "PASS: $test_fn"
  else
    echo "FAIL: $test_fn"
    exit 1
  fi
done

echo "所有面板身份/安装器回归测试通过 ✅"
