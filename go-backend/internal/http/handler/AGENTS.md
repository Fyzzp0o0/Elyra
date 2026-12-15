# BACKEND HTTP HANDLER KNOWLEDGE BASE

> **更新注记(2026-12-16 治理清理)**:原版本生成于 2.1.9-beta6(f45f960),所列
> `forward_limiters.go`、`group_mutations.go`、`user_mutations.go` 已不存在,域名录已大幅
> 演进,本文件按当前代码(治理清理批次后)重写。行数统计与结构拆分计划见治理工作区台账
> (ISSUE_REGISTER ELYRA-005/QUAL-003)。

## OVERVIEW
HTTP request handlers for the Elyra Admin API. Core business logic layer.
**Stack:** Go 1.25, net/http, GORM via Repository pattern.
规模:85 个非测试文件 / ~35.9k 行(单包,域拆分规划中)。

## STRUCTURE(按域分组,文件名前缀即域)
```
handler/
├── handler.go        # Handler 结构体 + Register 集中路由(~220 条)+ 登录/验证码/配置
├── request_helpers.go / security_utils.go / safe_fetch.go / config_access.go / storage.go
│                     # 请求解析、批量失败、安全工具、镜像拉取、存储
├── node_*.go         # 节点域:CRUD/安装/迁移/归档/调优/延迟/回程/探测/流量(13 文件)
├── tunnel_*.go       # 隧道域:mutations/state/runtime/protocols/遥测/质量探测/删除解析(12 文件)
├── forward_*.go      # 转发域:mutations/services
├── kernel*.go        # 内核与入站域:内核/入站/端口复用/链路/egress/probe(11 文件)
├── subscription*.go  # 订阅域:主订阅/模板/图标/IP 活动/流量(6 文件)
├── federation*.go / peer_share_*.go  # 联邦域:分享/运行时/资源/对等鉴权
├── flow_*.go         # 流量上传与策略域:batch/enforcement/ownership/protocol/validation
├── upgrade.go / system_upgrade*.go / release_*.go
│                     # 面板自升级(含 AutoUpgradeLoop)+ 节点升级 + 发布签名/版本
├── notify*.go / relay_latency.go / monitoring.go  # 通知、回程延迟、监控 API
├── status_*.go       # 公开状态页
├── github_*.go / passkey.go / users.go  # 登录方式与用户
├── gist_backup.go    # GitHub Gist 备份
├── diagnosis*.go     # 诊断与 NDJSON 流
├── jobs.go           # 16 个后台任务(StartBackgroundJobs)
├── remote_source.go / node_group.go / inbound_rate.go  # 远端源/节点组/入站限速
└── *_test.go         # 99 个测试文件
```

## WHERE TO LOOK
| Task | Location | Notes |
|------|----------|-------|
| **路由注册** | `handler.go` `Register` | 唯一注册点;新增路由必须在此登记,免 JWT 路由在 middleware/auth.go 白名单 |
| **节点命令下发** | `control_plane.go` | `sendNodeCommand*`;远程节点走 federation 通道 |
| **隧道下发** | `tunnel_runtime.go`(chains/services)+ `tunnel_state.go`(重建/校验) | `tunnel_mutations.go` 为表单入口 |
| **内核渲染与下发** | `kernel.go` 等 | 渲染在 internal/kernel,下发与状态在此 |
| **订阅生成** | `subscription.go` | 凭据/限额/拉取审计;模板在 internal/kernel/sub_template |
| **流量上报接收** | `flow_upload_protocol.go` | /flow/upload 与 /flow/upload/v2 |
| **升级** | `system_upgrade.go`(面板)+ `upgrade.go`(节点) | Guardd 协作见 cmd/Elyra-Guardd |
| **登录方式** | `handler.go`(密码)+ `passkey.go` + `github_login.go` | requirePasswordChange 仅前端跳转(见安全台账) |

## CONVENTIONS
- Inherits from parent: GORM via Repository pattern, JWT in Authorization header(无 Bearer)。
- Uses `repo.Repository` for DB access via `h.repo.XXX()` methods;事务由 Repository 开启,
  handler 在事务句柄内查询(并非字面上的"只经 Repository 方法")。
- Domain-driven file split: one file per functional area;既有 ~1500 行拆分约定在当前
  包内未严格执行(见 ISSUE_REGISTER ELYRA-005),域拆分治理见优化路线图 R-001。
- API 信封 {code,msg,data,ts};WS 命令响应为中文自由文本(无结构化错误码)。

## ANTI-PATTERNS
- Do NOT let handlers call `repo.DB()` directly outside a Repository-opened transaction.
- Do NOT change handler signatures without updating router.go.
- Do NOT add routes outside `Register`;do NOT remove legacy compat routes
  (双前缀 backup、v1 flow 端点等,见 ISSUE_REGISTER 兼容白名单)。

## COMMANDS
```bash
cd go-backend
go test ./internal/http/handler/...
```
