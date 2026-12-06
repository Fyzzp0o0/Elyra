#!/bin/bash
set -e

# 尽量使用 UTF-8 语言环境（老版本 bash 解析中文提示需要）
export LANG=en_US.UTF-8

# GitHub repo used for release downloads
REPO="Fyzzp0o0/Elyra"

# 固定版本号（Release 构建时自动填充，留空则获取最新版）
PINNED_VERSION=""

# 镜像加速配置（可由面板传入或交互式询问）
PROXY_ENABLED="${PROXY_ENABLED:-}"
PROXY_URL="${PROXY_URL:-}"
DEFAULT_PANEL_DEPLOY_DIR="/opt/Elyra-Panel"
PANEL_SERVICE="${ELYRA_PANEL_SERVICE:-Elyra-Panel}"
GUARDD_SERVICE="${ELYRA_GUARDD_SERVICE:-Elyra-Guardd}"
PANEL_SCRIPT_PATH="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/$(basename "${BASH_SOURCE[0]}")"

# GitHub 加速
maybe_proxy_url() {
  local url="$1"

  if [[ "$PROXY_ENABLED" == "false" ]]; then
    echo "$url"
    return
  fi

  local proxy="${PROXY_URL:-gcode.hostcentral.cc}"

  if [[ "$proxy" == https://* || "$proxy" == http://* ]]; then
    proxy="${proxy%/}"
  else
    proxy="https://${proxy%/}"
  fi

  echo "${proxy}/${url}"
}

ask_proxy_config() {
  if [[ -n "$PROXY_ENABLED" ]]; then
    return
  fi

  if [[ -n "$PROXY_URL" ]]; then
    PROXY_ENABLED="true"
    return
  fi

  echo ""
  echo "==============================================="
  echo "           GitHub 加速配置"
  echo "==============================================="
  if ! read -r -p "是否开启 GitHub 加速? (Y/n): " proxy_choice; then
    proxy_choice=""
  fi
  case "${proxy_choice:-y}" in
    n|N|no|NO)
      PROXY_ENABLED="false"
      PROXY_URL=""
      ;;
    *)
      PROXY_ENABLED="true"
      if ! read -r -p "加速地址 (回车使用默认 gcode.hostcentral.cc): " proxy_url; then
        proxy_url=""
      fi
      PROXY_URL="${proxy_url:-gcode.hostcentral.cc}"
      ;;
  esac
}

# 系统架构
get_architecture() {
  local arch
  arch="$(uname -m)"
  case "$arch" in
    x86_64|amd64) echo "amd64" ;;
    aarch64|arm64) echo "arm64" ;;
    *) echo "amd64" ;;
  esac
}

# 版本解析
resolve_latest_release_tag() {
  local url
  url="$(maybe_proxy_url "https://api.github.com/repos/${REPO}/releases/latest")"
  curl -fsSL --connect-timeout 10 "$url" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1
}

resolve_version() {
  local version
  if [[ -n "${ELYRA_VERSION:-}" ]]; then
    version="$ELYRA_VERSION"
  elif [[ -n "$PINNED_VERSION" ]]; then
    version="$PINNED_VERSION"
  else
    version="$(resolve_latest_release_tag)"
    if [[ -z "$version" ]]; then
      echo "❌ 无法获取最新版本号，请检查网络或手动设置 PINNED_VERSION" >&2
      exit 1
    fi
  fi
  echo "$version"
}

# 发布资源下载地址
release_asset_url() {
  local version="$1" filename="$2"
  maybe_proxy_url "https://github.com/${REPO}/releases/download/${version}/${filename}"
}

# 下载并校验发布资源
download_and_verify() {
  local version="$1" filename="$2" dest="$3"
  local url checksum expected actual

  url="$(release_asset_url "$version" "$filename")"
  echo "📥 下载 $filename ($version)..."
  curl -fL --connect-timeout 15 --retry 3 -o "$dest" "$url"

  echo "🔐 校验 $filename ..."
  checksum="$(curl -fsSL --connect-timeout 15 --retry 3 "$(release_asset_url "$version" "$filename.sha256")" | awk '{print $1}' | tr '[:upper:]' '[:lower:]')"
  actual="$(sha256sum "$dest" | awk '{print $1}' | tr '[:upper:]' '[:lower:]')"
  if [[ "$checksum" != "$actual" ]]; then
    echo "❌ $filename 校验失败（期望 ${checksum}，实际 ${actual}）" >&2
    rm -f "$dest"
    return 1
  fi
}

# .env 管理
upsert_env_var() {
  local file="$1" key="$2" value="$3" tmp
  tmp="$(mktemp)"
  touch "$file"
  if grep -q "^${key}=" "$file"; then
    sed "s|^${key}=.*|${key}=${value}|" "$file" > "$tmp"
  else
    cat "$file" > "$tmp"
    printf '%s=%s\n' "$key" "$value" >> "$tmp"
  fi
  mv "$tmp" "$file"
  chmod 600 "$file"
}

remove_env_var() {
  local file="$1" key="$2" tmp
  tmp="$(mktemp)"
  touch "$file"
  sed "/^${key}=/d" "$file" > "$tmp"
  mv "$tmp" "$file"
}

get_env_var() {
  local file="$1" key="$2"
  sed -n "s|^${key}=||p" "$file" | tail -n 1
}

generate_random() {
  local length="${1:-32}"
  # LC_ALL=C 让 tr 按字节处理 /dev/urandom，避免 macOS 下的非法字节报错
  LC_ALL=C tr -dc 'A-Za-z0-9' < /dev/urandom | head -c "$length" 2>/dev/null || date +%s | sha256sum | head -c "$length"
}

# 端口与部署目录
port_in_use() {
  local port="$1"
  if command -v ss >/dev/null 2>&1; then
    ss -tuln | grep -q ":${port} " && return 0 || return 1
  elif command -v netstat >/dev/null 2>&1; then
    netstat -tuln | grep -q ":${port} " && return 0 || return 1
  fi
  return 1
}

next_free_port() {
  local port="$1"
  while port_in_use "$port"; do
    port=$((port + 1))
  done
  echo "$port"
}

read_panel_port() {
  local key="$1" fallback="$2"
  local port="${!key:-}"
  if [[ -z "$port" ]]; then
    port="$(get_env_var "$DEPLOY_DIR/.env" "$key")"
  fi
  port="${port:-$fallback}"
  echo "$port"
}

resolve_deploy_dir() {
  DEPLOY_DIR="${PANEL_DEPLOY_DIR:-$DEFAULT_PANEL_DEPLOY_DIR}"
  if [[ -n "$PANEL_DEPLOY_DIR" ]]; then
    echo "ℹ️ 部署目录（PANEL_DEPLOY_DIR）: $DEPLOY_DIR"
    return
  fi
  if [[ -d "$DEPLOY_DIR" ]] && [[ -f "$DEPLOY_DIR/.env" ]]; then
    echo "ℹ️ 检测到已有面板部署目录: $DEPLOY_DIR"
    return
  fi
  if ! read -r -p "部署目录 [$DEPLOY_DIR]: " input; then
    input=""
  fi
  if [[ -n "$input" ]]; then
    DEPLOY_DIR="$input"
  fi
  case "$DEPLOY_DIR" in
    /*) ;;
    *) echo "❌ 部署目录必须是绝对路径" >&2; exit 1 ;;
  esac
}

# 健康检查
wait_for_backend_healthy() {
  local env_file="$DEPLOY_DIR/.env" scheme="http" port="$1" tries=60 extra=(-f -s -S)
  if [[ -n "$(get_env_var "$env_file" "SERVER_CERT_FILE")" ]]; then
    scheme="https"
    extra+=(-k)
  fi
  for _ in $(seq 1 "$tries"); do
    if curl "${extra[@]}" "${scheme}://127.0.0.1:${port}/flow/test" >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  return 1
}

# 面板监听端口:HTTPS 配置存在时为 443,否则 6365
panel_listen_port() {
  local env_file="$DEPLOY_DIR/.env" addr
  addr="$(get_env_var "$env_file" "SERVER_ADDR")"
  addr="${addr:-:6365}"
  echo "${addr##*:}"
}

# 依赖安装（只检查实际命令；ca-certificates 是软件包而非命令，
# 由 curl 作为依赖自动带入，不能放进 command -v 检查）
ensure_apt_packages() {
  local missing=()
  for cmd in curl tar gzip openssl; do
    command -v "$cmd" >/dev/null 2>&1 || missing+=("$cmd")
  done
  if [[ ${#missing[@]} -gt 0 ]] && command -v apt-get >/dev/null 2>&1; then
    echo "📦 安装依赖: ${missing[*]} ..."
    DEBIAN_FRONTEND=noninteractive apt-get update -qq
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq "${missing[@]}"
  fi
  for cmd in "${missing[@]}"; do
    command -v "$cmd" >/dev/null 2>&1 || { echo "❌ 缺少命令 ${cmd}，请手动安装" >&2; exit 1; }
  done
}

write_systemd_unit() {
  cat > "${ELYRA_SYSTEMD_DIR:-/etc/systemd/system}/${PANEL_SERVICE}.service" <<UNITEOF
[Unit]
Description=Elyra Panel (backend)
After=network-online.target postgresql.service
Wants=network-online.target

[Service]
Type=simple
ExecStart=${DEPLOY_DIR}/bin/Elyra-Panel
EnvironmentFile=${DEPLOY_DIR}/.env
WorkingDirectory=${DEPLOY_DIR}
Restart=on-failure
RestartSec=3
TimeoutStopSec=30
KillMode=mixed
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
UNITEOF
  systemctl daemon-reload
}

# 生成自签证书(CN=Elyra-Panel,10 年),用于首次启动即 443;
# 正式证书可随时经「配置 / 管理 HTTPS」替换。
ensure_self_signed_cert() {
  local tls_dir="$DEPLOY_DIR/tls" crt="$tls_dir/self-signed.crt" key="$tls_dir/self-signed.key"
  if [[ -f "$crt" && -f "$key" ]]; then
    SERVER_CERT_FILE="$crt"; SERVER_KEY_FILE="$key"
    return
  fi
  mkdir -p "$tls_dir"
  openssl req -x509 -newkey rsa:2048 -nodes -days 3650     -keyout "$key" -out "$crt"     -subj "/CN=Elyra-Panel/O=Elyra/C=US" >/dev/null 2>&1
  chmod 600 "$key"
  SERVER_CERT_FILE="$crt"; SERVER_KEY_FILE="$key"
  echo "🔐 已生成自签证书: $crt"
}


write_guardd_unit() {
  cat > "${ELYRA_SYSTEMD_DIR:-/etc/systemd/system}/${GUARDD_SERVICE}.service" <<UNITEOF
[Unit]
Description=Elyra Upgrade Guardian
After=network-online.target

[Service]
Type=simple
ExecStart=${DEPLOY_DIR}/bin/Elyra-Guardd
EnvironmentFile=${DEPLOY_DIR}/.env
Environment=PANEL_DEPLOY_DIR=${DEPLOY_DIR}
Environment=PANEL_SERVICE=${PANEL_SERVICE}
Environment=HEALTH_URL=http://127.0.0.1:${BACKEND_PORT}/flow/test
RuntimeDirectory=Elyra-Guard
Restart=on-failure
RestartSec=2
TimeoutStopSec=15
KillMode=mixed
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
UNITEOF
  systemctl daemon-reload
}

stage_panel_files() {
  local version="$1" arch="$2"
  local tmp
  tmp="$(mktemp -d)"

  # 更新路径不会走 prepare_panel_dirs,这里自建临时前端目录。
  rm -rf "$DEPLOY_DIR/web.new"
  mkdir -p "$DEPLOY_DIR/web.new"

  download_and_verify "$version" "Elyra-Panel-linux-${arch}" "$tmp/Elyra-Panel"
  chmod 0755 "$tmp/Elyra-Panel"
  if download_and_verify "$version" "Elyra-Guardd-linux-${arch}" "$tmp/Elyra-Guardd" 2>/dev/null; then
    chmod 0755 "$tmp/Elyra-Guardd"
    install -m 755 "$tmp/Elyra-Guardd" "$DEPLOY_DIR/bin/Elyra-Guardd"
    HAS_GUARDD=1
  else
    HAS_GUARDD=0
  fi
  download_and_verify "$version" "Elyra-Panel-frontend.tar.gz" "$tmp/frontend.tar.gz"
  tar -xzf "$tmp/frontend.tar.gz" -C "$DEPLOY_DIR/web.new"
  if [[ ! -f "$DEPLOY_DIR/web.new/index.html" ]]; then
    echo "❌ 前端包内容无效（缺少 index.html）" >&2
    rm -rf "$tmp"
    exit 1
  fi

  mv "$tmp/Elyra-Panel" "$DEPLOY_DIR/bin/Elyra-Panel"
  chmod 0755 "$DEPLOY_DIR/bin/Elyra-Panel"
  chown root:root "$DEPLOY_DIR/bin/Elyra-Panel"

  # 切换前端目录（tar 解压出的文件属主来自打包机，统一归 root）
  rm -rf "$DEPLOY_DIR/web"
  mv "$DEPLOY_DIR/web.new" "$DEPLOY_DIR/web"
  chown -R root:root "$DEPLOY_DIR/web"

  rm -rf "$tmp"
}

prepare_panel_dirs() {
  mkdir -p "$DEPLOY_DIR"/{bin,web,data,logs,backups}
  rm -rf "$DEPLOY_DIR/web.new" "$DEPLOY_DIR/web.upgrade.old"
  mkdir -p "$DEPLOY_DIR/web.new"
}

# 以 libpq 关键字格式拼接连接串(host/user/password/dbname),密码原样透传。
build_keyword_dsn() {
  local user="$1" pass="$2" db="$3"
  echo "host=127.0.0.1 user=${user} password=${pass} dbname=${db} port=5432 sslmode=disable"
}

prepare_postgres() {
  local db_user db_pass db_name
  db_user="${POSTGRES_USER:-elyrapanel}"
  db_pass="${POSTGRES_PASSWORD:-$(generate_random 24)}"
  db_name="${POSTGRES_DB:-elyrapanel}"

  if ! command -v psql >/dev/null 2>&1; then
    echo "📦 安装 PostgreSQL ..."
    DEBIAN_FRONTEND=noninteractive apt-get update -qq
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq postgresql postgresql-client
  fi
  systemctl enable --now postgresql 2>/dev/null || service postgresql start

  # 创建角色与数据库（幂等）
  sudo -u postgres psql -tAc "SELECT 1 FROM pg_roles WHERE rolname='${db_user}'" | grep -q 1 ||
    sudo -u postgres psql -c "CREATE USER ${db_user} WITH PASSWORD '${db_pass}';"
  sudo -u postgres psql -tAc "SELECT 1 FROM pg_database WHERE datname='${db_name}'" | grep -q 1 ||
    sudo -u postgres createdb -O "${db_user}" "${db_name}"

  POSTGRES_DB="$db_name"
  POSTGRES_USER="$db_user"
  POSTGRES_PASSWORD="$db_pass"
  # 关键字格式:密码原样写入(含 @ 等特殊字符无需转义),
  # 规避 URL 格式把密码里的 @ 当成分隔符的坑。
  DATABASE_URL="$(build_keyword_dsn "$db_user" "$db_pass" "$db_name")"
}

# 写入 .env
write_panel_env() {
  local db_type="$1" backend_port="$2" version="$3"
  local env_file="$DEPLOY_DIR/.env"

  touch "$env_file"
  chmod 600 "$env_file"
  upsert_env_var "$env_file" "SERVER_ADDR" ":${backend_port}"
  upsert_env_var "$env_file" "BACKEND_PORT" "$backend_port"
  upsert_env_var "$env_file" "PANEL_WEB_DIR" "$DEPLOY_DIR/web"
  upsert_env_var "$env_file" "LOG_DIR" "$DEPLOY_DIR/logs"
  upsert_env_var "$env_file" "STATUS_THEMES_DIR" "$DEPLOY_DIR/data/themes"
  upsert_env_var "$env_file" "TZ" "Asia/Shanghai"
  upsert_env_var "$env_file" "ELYRA_VERSION" "$version"
  if [[ -z "$(get_env_var "$env_file" "JWT_SECRET")" ]]; then
    upsert_env_var "$env_file" "JWT_SECRET" "$(generate_random 48)"
  fi

  case "$db_type" in
    postgres)
      upsert_env_var "$env_file" "DB_TYPE" "postgres"
      upsert_env_var "$env_file" "DATABASE_URL" "${DATABASE_URL}"
      # DB_PATH 在 postgres 模式下不参与连接，但 JWT 兜底文件等仍按它定位，保留以对齐部署目录
      upsert_env_var "$env_file" "DB_PATH" "$DEPLOY_DIR/data/Elyra-Panel.db"
      ;;
    sqlite)
      upsert_env_var "$env_file" "DB_TYPE" "sqlite"
      upsert_env_var "$env_file" "DB_PATH" "$DEPLOY_DIR/data/Elyra-Panel.db"
      ;;
  esac
}

# 安装面板
install_panel() {
  local version arch backend_port db_choice

  if [[ "$(id -u)" -ne 0 ]]; then
    echo "❌ 请以 root 运行此脚本" >&2
    exit 1
  fi
  if ! command -v systemctl >/dev/null 2>&1 || [[ ! -d /run/systemd/system ]]; then
    echo "❌ 未检测到 systemd，面板以 systemd 服务运行，无法继续" >&2
    exit 1
  fi

  ask_proxy_config
  ensure_apt_packages

  resolve_deploy_dir
  echo "📁 部署目录: $DEPLOY_DIR"

  arch="$(get_architecture)"
  version="$(resolve_version)"
  echo "🏷️  安装版本: $version (linux/${arch})"

  # 端口
  backend_port="$(next_free_port "$(read_panel_port BACKEND_PORT 6365)")"
  if [[ -n "${BACKEND_PORT:-}" ]]; then backend_port="$BACKEND_PORT"; fi
  echo "🔌 面板端口: $backend_port"

  # 数据库
  echo ""
  echo "选择数据库："
  echo "  1) PostgreSQL（本机安装/使用本机实例，推荐）"
  echo "  2) PostgreSQL（连接已有实例，填写连接串）"
  echo "  3) SQLite（单文件，开箱即用）"
  if [[ -n "${DB_TYPE:-}" ]]; then
    case "${DB_TYPE:-}" in
      postgres) db_choice="${DATABASE_URL:+2}" ;;
      sqlite) db_choice="3" ;;
    esac
  fi
  while [[ -z "$db_choice" ]]; do
    if ! read -r -p "请输入选项 [1]: " db_choice; then
      db_choice="1"
    fi
    case "${db_choice:-1}" in
      1|2|3) ;;
      *) db_choice="" ;;
    esac
  done

  case "$db_choice" in
    1)
      prepare_postgres
      DB_TYPE="postgres"
      ;;
    2)
      if [[ -z "${DATABASE_URL:-}" ]]; then
        read -r -p "PostgreSQL 连接串（postgres://用户:密码@主机:5432/库名?sslmode=disable）: " DATABASE_URL
      fi
      [[ -n "$DATABASE_URL" ]] || { echo "❌ 连接串不能为空" >&2; exit 1; }
      DB_TYPE="postgres"
      ;;
    3)
      DB_TYPE="sqlite"
      ;;
  esac

  # HTTPS(默认):证书已在环境变量/部署目录提供则直接启用;
  # 否则自动生成自签证书;用户可选纯 HTTP。
  local https_mode="y"
  if [[ -n "$(get_env_var "$DEPLOY_DIR/.env" "SERVER_CERT_FILE" 2>/dev/null)" || -n "${SERVER_CERT_FILE:-}" ]]; then
    https_mode="y"
  else
    read -r -p "启用 HTTPS（默认 443，PFG 式；无证书时自动生成自签）？(Y/n): " https_mode || https_mode="y"
  fi
  if [[ "${https_mode:-y}" == "y" || "${https_mode:-y}" == "Y" ]]; then
    if [[ -n "${SERVER_CERT_FILE:-}" ]]; then
      upsert_env_var "$DEPLOY_DIR/.env" "SERVER_CERT_FILE" "$SERVER_CERT_FILE"
      upsert_env_var "$DEPLOY_DIR/.env" "SERVER_KEY_FILE" "${SERVER_KEY_FILE:-}"
    elif [[ -f "$DEPLOY_DIR/tls/origin.crt" && -f "$DEPLOY_DIR/tls/origin.key" ]]; then
      upsert_env_var "$DEPLOY_DIR/.env" "SERVER_CERT_FILE" "$DEPLOY_DIR/tls/origin.crt"
      upsert_env_var "$DEPLOY_DIR/.env" "SERVER_KEY_FILE" "$DEPLOY_DIR/tls/origin.key"
    else
      ensure_self_signed_cert
      upsert_env_var "$DEPLOY_DIR/.env" "SERVER_CERT_FILE" "$SERVER_CERT_FILE"
      upsert_env_var "$DEPLOY_DIR/.env" "SERVER_KEY_FILE" "$SERVER_KEY_FILE"
    fi
    backend_port="443"
    upsert_env_var "$DEPLOY_DIR/.env" "BACKEND_PORT" "$backend_port"
  fi

  # 下载与部署
  prepare_panel_dirs
  stage_panel_files "$version" "$arch"
  write_panel_env "$DB_TYPE" "$backend_port" "$version"

  # systemd 服务
  write_systemd_unit
  if [[ "${HAS_GUARDD:-0}" == "1" ]] || [[ -x "$DEPLOY_DIR/bin/Elyra-Guardd" ]]; then
    write_guardd_unit
    systemctl enable "$GUARDD_SERVICE" 2>/dev/null || true
    systemctl restart "$GUARDD_SERVICE" 2>/dev/null || true
  fi
  systemctl enable "$PANEL_SERVICE" 2>/dev/null || true
  systemctl restart "$PANEL_SERVICE"
  echo "⏳ 等待后端启动..."
  if ! wait_for_backend_healthy "$backend_port"; then
    echo "❌ 后端健康检查失败，请查看日志: journalctl -u $PANEL_SERVICE -n 100" >&2
    exit 1
  fi
  echo "✅ 后端已启动"

  echo ""
  echo "==============================================="
  echo "✅ 面板安装完成"
  if [[ -n "$(get_env_var "$DEPLOY_DIR/.env" "SERVER_CERT_FILE")" ]]; then
    panel_url="https://<服务器IP或域名>"
  else
    panel_url="http://<服务器IP>:${backend_port}"
  fi
  echo "   访问地址: ${panel_url}（面板内置静态前端，无需 nginx）"
  echo "   默认账号: admin_user / admin_user（首次登录请立即修改）"
  echo "   部署目录: $DEPLOY_DIR"
  echo "   服务管理: systemctl status $PANEL_SERVICE"
  echo "   查看日志: journalctl -u $PANEL_SERVICE -f"
  echo "   面板自升级与一键更新已启用（设置 → 系统与升级）"
  echo "==============================================="
}

# 更新面板
update_panel() {
  local version arch backend_port backup_dir

  if [[ "$(id -u)" -ne 0 ]]; then
    echo "❌ 请以 root 运行此脚本" >&2
    exit 1
  fi
  resolve_deploy_dir
  if [[ ! -f "$DEPLOY_DIR/.env" ]] || [[ ! -f "$DEPLOY_DIR/bin/Elyra-Panel" ]]; then
    echo "❌ 未检测到 Elyra 面板部署（${DEPLOY_DIR}），请先安装" >&2
    exit 1
  fi

  ask_proxy_config
  arch="$(get_architecture)"
  version="$(resolve_version)"
  current="$(get_env_var "$DEPLOY_DIR/.env" "ELYRA_VERSION")"
  echo "🏷️  当前版本: ${current:-未知} → 目标版本: $version"

  if [[ "$current" == "$version" ]]; then
    read -r -p "版本相同，仍要重装该版本吗？(y/N): " confirm || confirm=""
    [[ "$confirm" == "y" || "$confirm" == "Y" ]] || { echo "已取消"; return; }
  fi

  backend_port="$(panel_listen_port)"
  backend_port="${backend_port:-6365}"

  backup_dir="$DEPLOY_DIR/backups/$(date +%Y%m%d%H%M%S)"
  mkdir -p "$backup_dir"
  cp -a "$DEPLOY_DIR/bin" "$backup_dir/bin" 2>/dev/null || true
  cp -a "$DEPLOY_DIR/web" "$backup_dir/web" 2>/dev/null || true
  cp -a "$DEPLOY_DIR/.env" "$backup_dir/.env" 2>/dev/null || true
  echo "💾 已备份到 $backup_dir"

  systemctl stop "$PANEL_SERVICE"
  stage_panel_files "$version" "$arch"
  upsert_env_var "$DEPLOY_DIR/.env" "ELYRA_VERSION" "$version"
  systemctl start "$PANEL_SERVICE"
  echo "⏳ 等待后端启动..."
  if ! wait_for_backend_healthy "$backend_port"; then
    echo "❌ 新版本启动失败，回滚到旧版本..."
    systemctl stop "$PANEL_SERVICE" || true
    cp -a "$backup_dir/bin/." "$DEPLOY_DIR/bin/" 2>/dev/null || true
    rm -rf "$DEPLOY_DIR/web"
    cp -a "$backup_dir/web" "$DEPLOY_DIR/web" 2>/dev/null || true
    cp -a "$backup_dir/.env" "$DEPLOY_DIR/.env" 2>/dev/null || true
    systemctl start "$PANEL_SERVICE" || true
    echo "❌ 已回滚，请检查日志: journalctl -u $PANEL_SERVICE -n 100" >&2
    exit 1
  fi
  echo "✅ 更新完成，当前版本: $version"
}

# 从 .env 的 DATABASE_URL 推导 PostgreSQL 库名/用户名(URL 与关键字格式均可)
derive_db_from_env() {
  local env_file="$1" url db_name="" db_user="" key val
  url="$(get_env_var "$env_file" "DATABASE_URL")"
  if [[ "$url" == postgres://* || "$url" == postgresql://* ]]; then
    # postgres://user:pass@host:port/dbname?...
    db_user="${url#*://}"; db_user="${db_user%%:*}"
    db_name="${url##*/}"; db_name="${db_name%%\?*}"
  else
    for pair in $url; do
      key="${pair%%=*}"; val="${pair#*=}"
      case "$key" in
        dbname) db_name="$val" ;;
        user) db_user="$val" ;;
      esac
    done
  fi
  echo "${db_name}|${db_user}"
}

# 百分号编码(用于构造必须为 URI 的第三方参数,如 pgloader 目标)
urlencode() {
  local out="" ch i
  for ((i = 0; i < ${#1}; i++)); do
    ch="${1:i:1}"
    case "$ch" in
      [A-Za-z0-9.~_-]) out+="$ch" ;;
      *) printf -v out '%s%%%02X' "$out" "'$ch" ;;
    esac
  done
  echo "$out"
}

# 卸载面板
uninstall_panel() {
  if [[ "$(id -u)" -ne 0 ]]; then
    echo "❌ 请以 root 运行此脚本" >&2
    exit 1
  fi
  resolve_deploy_dir

  read -r -p "确认卸载 Elyra 面板吗？(y/N): " confirm || confirm=""
  [[ "$confirm" == "y" || "$confirm" == "Y" ]] || { echo "已取消"; return; }

  # 删除部署目录前先推导数据库(避免 .env 先被删)
  local derived_db derived_db_name derived_db_user
  derived_db="$(derive_db_from_env "$DEPLOY_DIR/.env")"
  derived_db_name="${derived_db%%|*}"
  derived_db_user="${derived_db##*|}"

  if systemctl list-unit-files "$PANEL_SERVICE.service" 2>/dev/null | grep -q "$PANEL_SERVICE"; then
    systemctl disable --now "$PANEL_SERVICE" 2>/dev/null || true
  fi
  rm -f "${ELYRA_SYSTEMD_DIR:-/etc/systemd/system}/${PANEL_SERVICE}.service"
  systemctl daemon-reload

  read -r -p "删除部署目录 $DEPLOY_DIR 吗（含数据库与备份）？(y/N): " dir_confirm || dir_confirm=""
  if [[ "$dir_confirm" == "y" || "$dir_confirm" == "Y" ]]; then
    rm -rf "$DEPLOY_DIR"
    echo "🗑️  已删除部署目录"
  else
    echo "ℹ️  已保留部署目录: $DEPLOY_DIR"
  fi

  if [[ -n "$derived_db_name" ]]; then
    read -r -p "删除 PostgreSQL 数据库（${derived_db_name} / 用户 ${derived_db_user}）吗？(y/N): " db_confirm || db_confirm=""
    if [[ "$db_confirm" == "y" || "$db_confirm" == "Y" ]] && command -v psql >/dev/null 2>&1; then
      sudo -u postgres dropdb --if-exists "$derived_db_name"
      sudo -u postgres dropuser --if-exists "$derived_db_user"
      echo "🗑️  已删除数据库"
    fi
  fi

  echo "✅ 卸载完成"
}

# 迁移到 PostgreSQL
migrate_to_postgres() {
  if [[ "$(id -u)" -ne 0 ]]; then
    echo "❌ 请以 root 运行此脚本" >&2
    exit 1
  fi
  resolve_deploy_dir

  local db_type
  db_type="$(get_env_var "$DEPLOY_DIR/.env" "DB_TYPE")"
  if [[ "$db_type" == "postgres" ]]; then
    echo "ℹ️ 当前已在 PostgreSQL 上运行，无需迁移"
    return
  fi

  prepare_postgres

  echo "📦 安装 pgloader ..."
  DEBIAN_FRONTEND=noninteractive apt-get update -qq
  DEBIAN_FRONTEND=noninteractive apt-get install -y -qq pgloader || {
    echo "❌ pgloader 安装失败，请手动安装后重试，或参照文档手动迁移" >&2
    exit 1
  }

  local sqlite_path
  sqlite_path="$(get_env_var "$DEPLOY_DIR/.env" "DB_PATH")"
  sqlite_path="${sqlite_path:-$DEPLOY_DIR/data/Elyra-Panel.db}"
  if [[ ! -f "$sqlite_path" ]]; then
    echo "❌ 找不到 SQLite 数据库文件: $sqlite_path" >&2
    exit 1
  fi

  echo "💾 备份 SQLite 数据到 $DEPLOY_DIR/backups ..."
  mkdir -p "$DEPLOY_DIR/backups"
  cp -a "$sqlite_path" "$DEPLOY_DIR/backups/Elyra-Panel.db.bak.$(date +%s)"

  echo "🔄 使用 pgloader 迁移数据..."
  pgloader "$sqlite_path" "postgresql://$(urlencode "${POSTGRES_USER}"):$(urlencode "${POSTGRES_PASSWORD}")@127.0.0.1:5432/${POSTGRES_DB}?sslmode=disable"

  upsert_env_var "$DEPLOY_DIR/.env" "DB_TYPE" "postgres"
  upsert_env_var "$DEPLOY_DIR/.env" "DATABASE_URL" "postgres://${POSTGRES_USER}:${POSTGRES_PASSWORD}@127.0.0.1:5432/${POSTGRES_DB}?sslmode=disable"
  remove_env_var "$DEPLOY_DIR/.env" "DB_PATH"

  systemctl restart "$PANEL_SERVICE"
  echo "✅ 已迁移到 PostgreSQL 并重启面板。迁移完成后请在面板中核对数据。"
}

# HTTPS 配置（PFG 式：面板后端直接挂证书监听 443，无需 nginx/caddy）
is_valid_https_domain() {
  [[ "$1" =~ ^[A-Za-z0-9.-]+$ ]] && [[ "$1" == *.* ]]
}

configure_https() {
  if [[ "$(id -u)" -ne 0 ]]; then
    echo "❌ 请以 root 运行此脚本" >&2
    exit 1
  fi
  resolve_deploy_dir
  local env_file="$DEPLOY_DIR/.env"

  echo ""
  echo "配置 HTTPS（面板原生，无需反代）："
  echo "  1) 使用自定义证书（fullchain 证书 + 私钥，默认监听 443）"
  echo "  2) 查看 HTTPS 状态"
  echo "  3) 关闭 HTTPS（回滚为纯 HTTP 访问 :6365）"
  local choice
  if ! read -r -p "请输入选项 [1]: " choice; then
    choice="1"
  fi

  local domain=""
  case "${choice:-1}" in
    1)
      local cert_path key_path listen_port
      read -r -p "域名（用于 Passkey 来源与访问提示，可跳过）: " domain || domain=""
      [[ -z "$domain" ]] || is_valid_https_domain "$domain" || { echo "❌ 域名无效" >&2; exit 1; }
      read -r -p "证书路径（fullchain.crt）: " cert_path || cert_path=""
      read -r -p "私钥路径（privkey.key）: " key_path || key_path=""
      [[ -f "$cert_path" && -f "$key_path" ]] || { echo "❌ 证书或私钥文件不存在" >&2; exit 1; }
      read -r -p "监听端口 [443]: " listen_port || listen_port="443"
      listen_port="${listen_port:-443}"
      upsert_env_var "$env_file" "SERVER_CERT_FILE" "$cert_path"
      upsert_env_var "$env_file" "SERVER_KEY_FILE" "$key_path"
      upsert_env_var "$env_file" "SERVER_ADDR" ":${listen_port}"
      upsert_env_var "$env_file" "PANEL_WEB_DIR" "$DEPLOY_DIR/web"
      upsert_env_var "$env_file" "BACKEND_PORT" "$listen_port"
      systemctl restart "$PANEL_SERVICE"
      echo "⏳ 等待 HTTPS 后端启动..."
      if ! wait_for_backend_healthy "$listen_port"; then
        echo "❌ HTTPS 启动失败，请检查: journalctl -u $PANEL_SERVICE -n 100" >&2
        exit 1
      fi
      echo "✅ 已启用原生 HTTPS（监听 :${listen_port}），访问 https://${domain:-<服务器IP>}"
      ;;
    2)
      local cert key addr
      cert="$(get_env_var "$env_file" "SERVER_CERT_FILE")"
      key="$(get_env_var "$env_file" "SERVER_KEY_FILE")"
      addr="$(get_env_var "$env_file" "SERVER_ADDR")"
      echo "--- HTTPS 状态 ---"
      echo "证书: ${cert:-未配置}"
      echo "私钥: ${key:-未配置}"
      echo "监听: ${addr:-:6365}"
      if [[ -n "$cert" ]]; then
        systemctl is-active "$PANEL_SERVICE" || true
        curl -sk -o /dev/null -w "健康检查: %{http_code}\n" "https://127.0.0.1:${addr##*:}/flow/test" 2>/dev/null || echo "健康检查失败"
      fi
      ;;
    3)
      upsert_env_var "$env_file" "SERVER_CERT_FILE" ""
      upsert_env_var "$env_file" "SERVER_KEY_FILE" ""
      upsert_env_var "$env_file" "SERVER_ADDR" ":${backend_port}"
      upsert_env_var "$env_file" "BACKEND_PORT" "6365"
      systemctl restart "$PANEL_SERVICE"
      echo "✅ 已关闭 HTTPS，面板恢复纯 HTTP 访问（:6365）"
      ;;
  esac

  # Passkey 联动
  if [[ -n "$domain" ]] && [[ "$choice" == "1" ]]; then
    local origin="https://${domain}"
    read -r -p "将 Passkey 来源写入 ELYRA_WEBAUTHN_ORIGIN=$origin 吗？(Y/n): " pk || pk="y"
    case "${pk:-y}" in
      n|N) ;;
      *)
        upsert_env_var "$env_file" "ELYRA_WEBAUTHN_ORIGIN" "$origin"
        systemctl restart "$PANEL_SERVICE"
        echo "✅ 已写入并重启面板后端，Passkey 登录开箱即用"
        ;;
    esac
  fi
}

# 维护菜单
show_menu() {
  echo ""
  echo "==============================================="
  echo "           Elyra 面板维护菜单 (systemd)"
  echo "==============================================="
  echo "  1. 安装面板"
  echo "  2. 更新面板"
  echo "  3. 卸载面板"
  echo "  4. 迁移到 PostgreSQL"
  echo "  5. 配置 / 管理 HTTPS"
  echo "  0. 退出"
  echo "==============================================="
  local choice
  if ! read -r -p "请输入选项: " choice; then
    choice="0"
  fi
  case "$choice" in
    1) install_panel ;;
    2) update_panel ;;
    3) uninstall_panel ;;
    4) migrate_to_postgres ;;
    5) configure_https ;;
    0|"") exit 0 ;;
    *) echo "❌ 无效选项" ;;
  esac
}

# 脚本自删除（下载后一次性使用场景）
delete_self() {
  if [[ -n "${DELETE_SELF:-}" && -f "$PANEL_SCRIPT_PATH" ]]; then
    rm -f "$PANEL_SCRIPT_PATH"
  fi
}

main() {
  if [[ "$#" -gt 0 ]]; then
    case "$1" in
      install) install_panel ;;
      update) update_panel ;;
      uninstall) uninstall_panel ;;
      migrate) migrate_to_postgres ;;
      https) configure_https ;;
      *) echo "用法: $0 [install|update|uninstall|migrate|https]"; exit 1 ;;
    esac
    return
  fi
  while true; do
    show_menu
  done
}

# 执行主函数
main "$@"
