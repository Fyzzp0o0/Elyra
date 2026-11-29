# 安装面板

面板管理所有服务器、入站、隧道和订阅，以 **systemd 服务**直接部署在一台服务器上（无需 Docker）。服务器端（agent）的安装见 [安装 agent](./agent.md)。

## 环境要求

- Linux（推荐 Debian 10+ / Ubuntu 20.04+，需要 systemd）
- root 权限（脚本需要管理系统服务）
- 建议 1 核 1G 以上、有公网 IP 的服务器

## 一键安装

使用以下命令即可快速安装面板：

```bash
curl -L https://github.com/Fyzzp0o0/FLYX/releases/latest/download/panel_install.sh -o panel_install.sh && chmod +x panel_install.sh && ./panel_install.sh
```

**安装过程中会提示输入以下信息：**

- **前端端口**: 默认为 `6366`
- **后端端口**: 默认为 `6365`
- **数据库**: PostgreSQL（本机自动安装/建库，推荐）、连接已有 PostgreSQL、或 SQLite

端口已被占用（例如同一台服务器上装了 flux-panel 或 FLVX）时，脚本会建议下一个空闲端口。面板文件默认放在 `/opt/flyx-panel`，可用 `PANEL_DEPLOY_DIR=/path ./panel_install.sh` 指定。和其他面板共存见 [和 flux-panel / FLVX 装在同一台服务器](./upgrade.md#和-flux-panel-flvx-装在同一台服务器)。

脚本会自动完成：

- 下载并校验面板后端二进制（`paneld-linux-amd64` / `paneld-linux-arm64`）与前端静态包（`flyx-frontend.tar.gz`）
- 写入 systemd 服务 `flyx-panel.service`（`ExecStart=/opt/flyx-panel/bin/paneld`）
- 安装 nginx 作为前端静态服务器与 API 反向代理（监听前端端口，`/api` 转发到后端端口）
- 按需安装 PostgreSQL 并创建 `flyx_panel` 库与用户
- 生成随机的 `JWT_SECRET` 写入 `.env`

面板以宿主机网络直接运行，天然支持 IPv6，无需额外配置。

## 部署结构

```txt
/opt/flyx-panel/
├── .env                 # 面板配置（JWT_SECRET、数据库等，权限 600）
├── bin/paneld           # 后端二进制
├── web/                 # 前端静态资源（nginx 站点根目录）
├── data/                # SQLite 数据与状态页主题（使用 PostgreSQL 时仅存主题）
├── logs/                # 后端日志
├── backups/             # 更新前的自动备份
└── upgrade.sh           # 面板内自升级 helper（由后端生成）
```

## 访问面板

安装完成后，访问：
`http://<服务器IP>:<前端端口>` (默认: `http://<服务器IP>:6366`)

**默认管理员账号：**

- 用户名: `admin_user`
- 密码: `admin_user`

::: warning
首次登录后请立即在“我的 / 个人资料”里修改默认密码。
:::

## 服务管理

```bash
systemctl status flyx-panel     # 面板后端状态
journalctl -u flyx-panel -f     # 后端日志
systemctl restart flyx-panel    # 重启后端
systemctl status nginx          # 前端 / 反向代理状态
```

## 维护菜单

再次运行 `./panel_install.sh` 脚本可以看到管理菜单：

1. 安装面板
2. 更新面板
3. 卸载面板
4. 迁移到 PostgreSQL（见 [PostgreSQL](./postgresql.md)）
5. 配置 / 管理 HTTPS（自动申请 Let's Encrypt 证书、自定义证书、查看状态或关闭回滚）
0. 退出

也可以在 **设置 → 系统与升级** 中检查更新并一键升级（自升级会把新二进制与前端下载到部署目录，由 systemd 临时单元交换文件并重启服务，失败自动回滚）。

## 下一步

1. **设置 → 基本** 里填写“面板后端地址”（`ip:port` 或 `域名:port`），服务器用它连接面板，可以套 CDN / HTTPS
2. [安装 agent](./agent.md)

## 配置 HTTPS（推荐）

### 方式一：通过 `panel_install.sh` 一键配置（推荐）

随时运行 `./panel_install.sh` 选择 **`5. 配置 / 管理 HTTPS`**：

- **自动申请证书（Let's Encrypt）**：输入已解析到本机的域名，脚本会安装宿主机 Caddy 并生成 `/etc/caddy/Caddyfile`（反向代理到 `127.0.0.1:前端端口`），自动申请与续期证书，支持 WebSocket 与 SSE 诊断流。
- **使用自定义证书**：支持填写自有 `.pem`/`.crt` 与 `.key` 路径以及自定义监听端口（例如 `8443` 或 `127.0.0.1:8443`，便于与 443 TCP SNI 复用共存）。
- **Passkey 联动**：开启 HTTPS 后会自动提示写入 `FLYX_WEBAUTHN_ORIGIN` 并重启后端，使 Passkey 登录开箱即用。
- **关闭回滚**：菜单中选择「关闭 HTTPS」即删除 Caddyfile（原文件保留为 `.bak`），恢复纯 HTTP 访问。

### 方式二：手动在宿主机安装 Caddy

如果你希望自行管理宿主机上的 Caddy，也可以按以下步骤配置：

#### 安装 Caddy

```bash
# Debian / Ubuntu
sudo apt install -y debian-keyring debian-archive-keyring apt-transport-https curl
curl -1sLf 'https://dl.cloudflare.com/content/v1/e2qwFJ2fRP2b2q/stable/gpg.key' | sudo gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
curl -1sLf 'https://dl.cloudflare.com/content/v1/e2qwFJ2fRP2b2q/stable/debian.deb.txt' | sudo tee /etc/apt/sources.list.d/caddy-stable.list
sudo apt update
sudo apt install caddy
```

其他系统请参考 [Caddy 官方安装文档](https://caddyserver.com/docs/install)。

#### 配置 Caddyfile

编辑 Caddy 配置文件：

```bash
sudo nano /etc/caddy/Caddyfile
```

将 `panel.example.com` 替换为你自己的域名：

```txt
panel.example.com {
    reverse_proxy localhost:6366
}
```

Caddy 会自动为域名申请和续期 HTTPS 证书，无需额外配置。

#### 重启 Caddy

```bash
sudo systemctl restart caddy
```

### 注意事项

- 确保域名已正确解析到服务器 IP。
- 使用自动申请证书时，确保服务器防火墙放行了 **80** 和 **443** 端口。
- 使用反向代理后，可以在 `.env` 中将前端端口改为仅监听本地，避免直接暴露（nginx 监听地址写在站点配置里，改端口后重跑脚本维护菜单即可，或手动修改 `/etc/nginx/sites-available/flyx-panel`）：

升级见 [升级](./upgrade.md)。
