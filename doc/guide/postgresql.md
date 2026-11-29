# PostgreSQL 数据库指南

FLYX 默认使用 SQLite 作为数据库，同时也内置了对 PostgreSQL 的完整支持。systemd 部署时，安装脚本可直接使用本机 PostgreSQL（自动安装并建库），也可以连接已有实例。本文档介绍如何使用 PostgreSQL 部署面板、从 SQLite 迁移以及日常维护。

## 一、SQLite 与 PostgreSQL 对比

| 特性 | SQLite | PostgreSQL |
|------|--------|------------|
| **部署复杂度** | 零配置，开箱即用 | 需要额外的数据库服务 |
| **并发性能** | 适合小规模单机使用 | 支持高并发读写 |
| **数据规模** | 适合中小规模数据 | 适合大规模数据 |
| **备份与恢复** | 直接复制文件 | 支持逻辑备份与物理备份 |
| **高可用** | 不支持 | 支持主从复制、流复制 |

**建议**：如果你只是个人使用或小团队使用，SQLite 完全够用。如果服务器多，推荐使用 PostgreSQL。

---

## 二、环境变量说明

以下环境变量用于配置数据库连接，在部署目录（默认 `/opt/flyx-panel`）的 `.env` 文件中设置，由 systemd 服务的 `EnvironmentFile` 载入。修改后执行 `systemctl restart flyx-panel` 生效。

| 变量名 | 说明 | 默认值 | 示例 |
|--------|------|--------|------|
| `DB_TYPE` | 数据库类型，`sqlite` 或 `postgres` | `sqlite` | `postgres` |
| `DATABASE_URL` | PostgreSQL 连接字符串（仅 `DB_TYPE=postgres` 时必填） | 空 | `postgres://flyx_panel:密码@127.0.0.1:5432/flyx_panel?sslmode=disable` |
| `DB_PATH` | SQLite 数据库文件路径（仅 `DB_TYPE=sqlite` 时使用） | `/app/data/gost.db` | `/opt/flyx-panel/data/gost.db` |

安装脚本使用本机 PostgreSQL 时还会记录以下变量（供迁移与卸载复用）：

| 变量名 | 说明 | 默认值 |
|--------|------|--------|
| `POSTGRES_DB` | 数据库名称 | `flyx_panel` |
| `POSTGRES_USER` | 数据库用户名 | `flyx_panel` |
| `POSTGRES_PASSWORD` | 数据库密码（安装脚本自动随机生成） | — |

> ⚠️ **安全提示**：密码由脚本随机生成并写入 `.env`（权限 600）；手动创建时请务必使用强密码！

---

## 三、全新部署（systemd + PostgreSQL）

### 方式 A：安装脚本自动部署（推荐）

运行 `./panel_install.sh` 选择 `1. 安装面板`，数据库选择 `1) PostgreSQL（本机安装/使用本机实例）`。脚本会自动：

1. 安装 PostgreSQL 并启用 `postgresql` 服务
2. 创建 `flyx_panel` 用户（随机强密码）与数据库
3. 把 `DB_TYPE=postgres` 和 `DATABASE_URL` 写入 `.env`
4. 启动面板并等待后端健康检查通过

### 方式 B：使用已有实例

数据库选择 `2) PostgreSQL（连接已有实例）`，输入连接串即可，例如：

```bash
DATABASE_URL=postgres://flyx_panel:你的强密码@127.0.0.1:5432/flyx_panel?sslmode=disable
```

> 📌 如果 PostgreSQL 在远程服务器且启用了 SSL，请将 `sslmode=disable` 改为 `sslmode=require` 或 `sslmode=verify-full`。

### 方式 C：手动准备 PostgreSQL

在目标 PostgreSQL 服务器上创建数据库和用户：

```sql
CREATE USER flyx_panel WITH PASSWORD '你的强密码';
CREATE DATABASE flyx_panel OWNER flyx_panel;
```

然后在 `/opt/flyx-panel/.env` 中写入：

```bash
DB_TYPE=postgres
DATABASE_URL=postgres://flyx_panel:你的强密码@127.0.0.1:5432/flyx_panel?sslmode=disable
```

并重启服务：

```bash
systemctl restart flyx-panel
```

### 验证

```bash
# 后端日志，确认连接 PostgreSQL 成功
journalctl -u flyx-panel -n 50

# PostgreSQL 服务状态
systemctl status postgresql
```

---

## 四、从 SQLite 迁移到 PostgreSQL

如果你已经在使用 SQLite 并且希望迁移到 PostgreSQL，请按照以下步骤操作。

### 快速方式：脚本菜单一键迁移（推荐）

如果你是通过安装脚本部署面板，可直接执行：

```bash
./panel_install.sh
# 选择 4. 迁移到 PostgreSQL
```

脚本会自动完成以下操作：

- 备份 SQLite 数据到 `部署目录/backups/`（`gost.db.bak.<时间戳>`）
- 安装并启动 PostgreSQL，创建用户与数据库
- 安装 `pgloader` 并导入 SQLite 数据
- 自动写入 `.env` 的 `DB_TYPE=postgres` 与 `DATABASE_URL`（移除 `DB_PATH`）
- 重启服务并等待后端健康检查

### 手动方式：按步骤迁移

#### 1. 备份 SQLite 数据

```bash
cp -a /opt/flyx-panel/data/gost.db /opt/flyx-panel/backups/gost.db.bak
```

#### 2. 准备 PostgreSQL

```bash
sudo -u postgres psql -c "CREATE USER flyx_panel WITH PASSWORD '你的强密码';"
sudo -u postgres createdb -O flyx_panel flyx_panel
```

#### 3. 使用 pgloader 迁移数据

```bash
sudo apt install pgloader
pgloader /opt/flyx-panel/data/gost.db "postgresql://flyx_panel:你的强密码@127.0.0.1:5432/flyx_panel?sslmode=disable"
```

#### 4. 切换到 PostgreSQL 并重启

```bash
# 编辑 /opt/flyx-panel/.env：
#   DB_TYPE=postgres
#   DATABASE_URL=postgres://flyx_panel:你的强密码@127.0.0.1:5432/flyx_panel?sslmode=disable
#   （删除 DB_PATH）
systemctl restart flyx-panel
```

#### 5. 验证迁移

登录面板后，检查以下数据是否完整：

- 用户列表和权限
- 服务器信息和状态
- 隧道配置
- 转发规则
- 流量统计数据

---

## 五、数据备份与恢复

### 逻辑备份（pg_dump）

```bash
# 备份
sudo -u postgres pg_dump flyx_panel > backup_$(date +%Y%m%d_%H%M%S).sql

# 恢复
sudo -u postgres psql flyx_panel < backup_20260101_120000.sql
```

### 定时备份（cron）

创建备份脚本 `/opt/flyx-panel/backup.sh`：

```bash
#!/bin/bash
BACKUP_DIR="/opt/flyx-panel/backups"
mkdir -p "$BACKUP_DIR"
sudo -u postgres pg_dump flyx_panel | gzip > "$BACKUP_DIR/flyx_$(date +%Y%m%d_%H%M%S).sql.gz"
# 清理 30 天前的备份
find "$BACKUP_DIR" -name "flyx_*.sql.gz" -mtime +30 -delete
```

添加 cron 任务（每天凌晨 3 点执行）：

```bash
chmod +x /opt/flyx-panel/backup.sh
echo "0 3 * * * /opt/flyx-panel/backup.sh" | crontab -
```

---

## 六、常见问题

### Q: 切换到 PostgreSQL 后启动失败，提示连接被拒绝？

**A**:
1. 确认 PostgreSQL 服务已启动：`systemctl status postgresql`。
2. 确认 `DATABASE_URL` 中的主机名、端口、用户名、密码正确（本机通常为 `127.0.0.1:5432`）。
3. 查看后端日志定位错误：`journalctl -u flyx-panel -n 100`。

### Q: pgloader 迁移时报错？

**A**:
1. 确认 PostgreSQL 服务正常：`pg_isready`。
2. 确认目标库可连接：`psql "postgresql://flyx_panel:密码@127.0.0.1:5432/flyx_panel"`。
3. 如果数据库已有表结构，pgloader 可能会报冲突。可以先清空目标数据库后重试。

### Q: 如何查看当前使用的数据库类型？

**A**: 查看 `.env` 中的 `DB_TYPE`：

```bash
grep '^DB_TYPE=' /opt/flyx-panel/.env
```

### Q: 可以同时使用 SQLite 和 PostgreSQL 吗？

**A**: 不可以。`DB_TYPE` 只能设置为 `sqlite` 或 `postgres` 之一。后端启动时根据此配置连接对应的数据库。

### Q: PostgreSQL 数据存储在哪里？

**A**: 在本机 PostgreSQL 的默认数据目录（Debian 为 `/var/lib/postgresql/<版本>/main`）。可配合 `pg_dump` 逻辑备份或 PostgreSQL 自身的主从复制做高可用。
