# Elyra 全量改名与兼容清理方案(默认不向下兼容)

> 决策背景:项目初期、无真实业务存量,按用户要求**默认不向下兼容**,一次改到位;
> 但改名**不得影响**项目原本的功能、UI、接口、API 与各类脚本的运行。
> 本文逐项列出"现状 → 目标 → 影响面 → 改进/缓解",改前对照,改后按清单回归。
> 结论标记:🟢 纯文案/默认值(零功能风险)/ 🟡 需跨文件同步 / 🔴 跨仓库或破坏旧 Agent 联通(需同一窗口发布)。

---

## A. 显示名与品牌(前端)

| # | 现状 | 改为 | 影响面 | 结论与改法 |
|---|---|---|---|---|
| A1 | `index.html`:`<title>Elyra</title>`、`og:title`、`apple-mobile-web-app-title` | `Elyra Panel` | 浏览器标题/分享卡片/添加到主屏名称 | 🟢 纯文案。改 `vite-frontend/index.html` 三处;前端构建即可 |
| A2 | `vite-frontend/src/config/site.ts` 中 `name: "Elyra"`(登录页/侧栏/页脚) | `Elyra Panel` | 面板内显示名 | 🟢 纯文案,不涉及接口 |
| A3 | 状态页 `status-theme/status-page.tsx` 品牌串(如有"Elyra") | 保持"Elyra"或统一 `Elyra Panel`(以 UI 视觉为准) | 公开状态页 | 🟢 建议保持短名"Elyra",只改面板后台显示名 |
| A4 | localStorage key `elyra:theme`、`elyra-status:view` | **不改** | 若改 key,老用户主题/视图偏好 = 丢失(属功能影响) | 🟢 保持。文档注明"内部 key 非显示名,不动" |

## B. 二进制与 Release 资产(升级链路,🟡 重点)

| # | 现状 | 改为 | 影响面 | 结论与改法 |
|---|---|---|---|---|
| B1 | 二进制 `paneld`、`guardd`;资产 `paneld-linux-{amd64,arm64}`、`guardd-linux-{amd64,arm64}` | 二进制 `Elyra-Panel`、`Elyra-Guardd`;资产 `Elyra-Panel-linux-{amd64,arm64}`、`Elyra-Guardd-linux-{amd64,arm64}` | ①`release-panel.yml` 构建产物名与上传名;②`panel_install.sh` 的 `download_and_verify`/`stage_panel_files`;③`system_upgrade.go` 的资产名常量(自升级下载);④升级 helper 脚本里的 `BIN_DIR/paneld` 路径;⑤`test-project-identity.sh` 断言 | 🟡 五处同版本同步改。风险:老版本面板"自升级"仍按旧资产名下载 → 404 → 升级失败。**不向下兼容 = 接受**,缓解:5.7.0 发布说明注明"本版需重装/由 5.6.1 用新脚本升级" |
| B2 | 前端资产 `elyra-frontend.tar.gz` | `Elyra-Panel-frontend.tar.gz` | `system_upgrade.go` 的 `frontendAssetName`、installer 下载、release 上传 | 🟡 同 B1,三处同步 |
| B3 | 校验资产 `*.sha256`、`*.sha256.sig` 的生成/下载逻辑 | 文件名随 B1/B2 联动(逻辑不变) | release 流程 + 自升级校验 | 🟡 仅文件名,随动 |

## C. 数据库

| # | 现状 | 改为 | 影响面 | 结论与改法 |
|---|---|---|---|---|
| C1 | 安装脚本默认库名/用户名 `elyra_panel` | 默认 `elyrapanel`(全小写,避免 PostgreSQL 未加引号自动转小写的大小写坑,参照 Fyzzp0o0 踩坑) | 全新安装的默认库;已存在实例 = 用户自填连接串 = 不受影响 | 🟢 默认值。改 `prepare_postgres` 两处默认 |
| C2 | **卸载脚本硬编码** `dropdb/dropuser elyra_panel` | 从 `.env` 的 `DATABASE_URL` 解析库名/用户名推导;解析不到 → 交互询问;不再硬编码 | 卸载流程(删错库风险) | 🟢 改进。实现 `derive_db_from_env()`;关键字格式与 URL 格式都支持;测试补用例 |
| C3 | SQLite 默认文件 `gost.db`(installer `DB_PATH` + config 兜底 `/app/data/gost.db`) | `Elyra-Panel.db`(installer 写入;config 兜底同步) | 全新安装默认路径;老部署 .env 已写死旧值 = 不受影响 | 🟢 默认值,两处同步 |

## D. 服务与运行时(上轮已完成的继续收尾)

| # | 现状 | 改为 | 影响面 | 结论与改法 |
|---|---|---|---|---|
| D1 | `/opt/elyra-panel`、`elyra-panel.service`、`elyra-guardd.service` | `/opt/Elyra-Panel`、`Elyra-Panel.service`、`Elyra-Guardd.service` | 安装脚本默认值、guardd 默认值、升级单元名 | ✅ 已改(5.6.1) |
| D2 | `write_guardd_unit` 的 `RuntimeDirectory=elyra-guard` | `RuntimeDirectory=Elyra-Guard` | 仅 /run 下的运行时目录名 | 🟢 改单元模板 |
| D3 | guardd socket/日志前缀 `elyra-guardd 就绪` | `Elyra-Guardd 就绪`(日志)、内部 socket 文件名检查后统一 | 日志可读性 | 🟢 文案 |

## E. 环境变量与协议头(🔴 需与 Agent 同窗口)

| # | 现状 | 改为 | 影响面 | 结论与改法 |
|---|---|---|---|---|
| E1 | 面板读 `ELYRA_VERSION`;老 .env 残留 `FLYX_VERSION` | installer 只写 `ELYRA_VERSION`,文档标注 `FLYX_VERSION` 已废弃 | 升级判定 | 🟢 清理脚本与文档 |
| E2 | 面板↔Agent 协议头 `X-Flyx-Secret`、`X-Flyx-Bootstrap`(面板校验 + Agent 上报) | `X-Elyra-Secret`、`X-Elyra-Bootstrap` | **跨仓库**:面板 `ws/server.go` + 校验处 + e2e/测试;Agent 仓库的 WS 客户端发送处。旧 Agent 将无法接入(默认不向下兼容 = 接受) | 🔴 两仓库同版本发布;用户需重装全部 Agent;测试两侧同步改 |
| E3 | Agent 服务名 `flyx-agent`(Agent 仓库安装脚本/面板下发命令中若引用) | `Elyra-Agent`(service 名 + /etc/Elyra-Agent 目录) | 节点侧服务与目录 | 🔴 与 E2 同一窗口;面板若下发服务名需同步 grep |
| E4 | 模块名/import 路径 `go-backend/...`、`github.com/go-gost/x` | **不改** | 纯内部标识;改 = 全仓 import 大动、对用户零收益、回归风险高 | 🟢 文档注明"刻意保留" |

## F. 日志、CI 与文档

| # | 现状 | 改为 | 影响面 | 结论与改法 |
|---|---|---|---|---|
| F1 | 启动日志 `starting go-backend on` | `starting Elyra-Panel on` | 仅日志;健康检查/监控脚本若 grep 旧串需同步(自查无) | 🟢 文案 |
| F2 | CI/release job 名、产物名(与 B1/B2 联动)、`test-project-identity.sh` 断言 | 随 B 同步 | CI 流程 | 🟡 随动 |
| F3 | README、CHANGELOG、docs 中的旧名/旧路径 | 统一大写名 + 新默认值 | 文档一致性 | 🟢 |

---

## 发布节奏与验收清单

1. **5.7.0 一次性完成 A–F**,面板 + Agent 两仓库同一窗口发版;
2. 测试机(151.242.224.31)全新安装 5.7.0 验收:
   - [ ] 目录 `/opt/Elyra-Panel`、服务 `Elyra-Panel`/`Elyra-Guardd`;
   - [ ] 标题/登录页显示 `Elyra Panel`;
   - [ ] 全新安装默认 SQLite = `Elyra-Panel.db`;Postgres 默认库 `elyrapanel`;
   - [ ] 卸载脚本按 `.env` 推导库名(不再硬编码);
   - [ ] 自升级/一键更新(新资产名)走通一次;
   - [ ] Agent 重装后上线、上报、入站/转发全流程;
3. 回归:后端全量测试 + 前端构建 + `test-project-identity.sh` + 安装/卸载脚本实跑;
4. 兼容声明:5.7.0 起老版本自升级失效(需重装),README/Release 注明。

## 明确不做(以免误伤功能/接口)

- ❌ 不改任何 HTTP API 路径与响应字段(`/api/v1/*`、`/flow/*`、`/status*`、WS 协议帧);
- ❌ 不改数据库表名/列名(只改"默认新库名"与"卸载推导");
- ❌ 不改 localStorage key、配置文件格式(如 gost.json 的字段);
- ❌ 不改模块 import 路径与 Agent 的 gost 协议本身(只改外层 HTTP 头名)。
