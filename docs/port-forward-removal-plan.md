# 「端口转发」隧道类型完整剥离方案（仅调查结论，未改任何代码）

> 仓库：`/tmp/elyra-panel`（面板：go-backend + vite-frontend）、`/tmp/elyra-agent`（Agent：go-gost）
> 结论原则：只保留「隧道转发」（type=2），删除「端口转发」（type=1）及其专属「转发引擎」（面板转发 / realm）。旧数据不兼容、直接删。
> 所有行号为审计时快照的行号，改动前请以当时文件为准。

---

## 0. 语义总览（先弄清“类型”到底影响什么）

- 隧道 `type` 是魔法数字，无常量定义：
  - `1 = 端口转发`：入口服务器**直接监听端口**（监听端口在转发规则的 `forward_port` 表上），把流量直连转发到目标地址，无转发链/无出口服务器。
  - `2 = 隧道转发`：入口 → 转发链（可选）→ 出口，走 GOST Secure/SecureX 链路（`chain_tunnel` 三态 chainType 1/2/3）。
- 端口转发的“转发引擎”是**隧道级字段 `tunnel.engine`**（仅 type=1 有意义）：
  - `""`（前端显示为“面板转发”，后端校验允许 `""`/`gost`）= Agent 自带 GOST 转发器（默认、支持限速/连接数限制）。
  - `"realm"` = 面板在入口节点上安装并托管 zhboner/realm 2.9.6，由 realm 跑该隧道的转发（不支持限速/连接数限制）。
- 节点级 `forward_mode`（agent / nftables）是**另一个维度**，但 nftables 模式只对 type=1 隧道开放（见 §4.2 高风险点）。
- **sing-box 渲染与隧道类型无关**：sing-box/xray/snell/mieru 内核只渲染入站（订阅用户），不含端口转发分支；端口转发的运行时在 GOST Agent 服务（`forward_services.go`）与 realm/nftables 三条路径里。排查结论见 §3.5。

---

## 1. 现状清单（文件:行号 + 说明）

### 1.1 后端：类型语义与入口

| 位置 | 说明 |
|---|---|
| `go-backend/internal/store/model/model.go:316-339` | `Tunnel.Type int`（无默认值，GORM 不迁移旧表），`Tunnel.Engine string`（`:334-338`，注释明确 “realm = port forward tunnels only”）。 |
| `go-backend/internal/store/model/model.go:815-832` | `TunnelBackup` 同时携带 `Type` 与 `Engine`（备份/恢复 JSON 结构）。 |
| `go-backend/internal/http/handler/tunnel_mutations.go:52` | 创建时 `typeVal := asInt(req["type"], 1)` —— **默认值就是 1（端口转发）**，剥离后必须改为 2 或强制校验。 |
| `go-backend/internal/http/handler/tunnel_mutations.go:103-110` | 创建：`normalizeTunnelEngine` + `engine==realm` 时 `validateRealmTunnelTx`。 |
| `go-backend/internal/http/handler/tunnel_mutations.go:120-160` | 创建：`typeVal == 1` 且入口是远程服务器时，调 `fc.CreateTunnel(...)` 在对方面板建隧道（远程分享端口依赖，见 §4.1）。 |
| `go-backend/internal/http/handler/tunnel_mutations.go:446-456` | 更新：engine 归一化 + realm 校验（`validationTx`）。 |
| `go-backend/internal/http/handler/tunnel_mutations.go:507` | 更新：`oldTunnel.Type == 2 && typeVal != 2` 时 `cleanupTunnelRuntime`（类型 2→1 的清理，剥离后死代码）。 |
| `go-backend/internal/http/handler/tunnel_mutations.go:605-617` | 更新：仅 `typeVal == 2` 走 `applyTunnelRuntime` / `applyTunnelRuntimeUpsert`（含回滚分支 `oldTunnel.Type != 2`）。 |
| `go-backend/internal/http/handler/tunnel_mutations.go:629-642` | 更新：`switchTunnelEngine`（engine 变化时在 realm 与 Agent 服务间切换）与 `engine == realm` 时的 `syncRealmNodes`。 |
| `go-backend/internal/http/handler/tunnel_mutations.go:663-670` | `tunnelForwardRuntimeNeedsSync(oldType, newType, ...)` —— 类型变化触发转发服务重下发。 |
| `go-backend/internal/http/handler/tunnel_mutations.go:248-268` | `cleanupTunnelRuntime`：`tunnel.Type != 2` 直接 return（type-1 无 GOST 链路）。 |
| `go-backend/internal/http/handler/tunnel_mutations.go:723-730` | 删除转发时：`tunnelIsRealm(tunnel)` → `syncRealmNodes` 重渲染。 |
| `go-backend/internal/http/handler/tunnel_mutations.go:1116,1221` | 重新下发 `redeployTunnelAndForwards` 仅 type==2 重建链路；`tunnelIsRealm` 分支。 |
| `go-backend/internal/http/handler/tunnel_state.go:170-260` | `prepareTunnelCreateState`：**仅 `tunnelType == 2`** 才解析出口、分配出口/链端口（`PickNodePortTx`）。 |
| `go-backend/internal/http/handler/tunnel_state.go:318-321` | `validateTunnelRuntimeBeforeApply`：`state.Type != 2` 直接跳过（type-1 无运行时校验）。 |
| `go-backend/internal/http/handler/tunnel_runtime.go:34-38` | `applyTunnelRuntimeWithMode`：`state.Type != 2` 直接返回（不下发 GOST 链路）。 |

### 1.2 后端：端口转发专属校验 / 分支

| 位置 | 说明 |
|---|---|
| `go-backend/internal/http/handler/nftables_runtime.go:60-84` | `tunnelUsesNftables`（按入口节点 forward_mode 判断）。 |
| `go-backend/internal/http/handler/nftables_runtime.go:77-79` | `validateNftablesForwardRequest`：`tunnel.Type != 1` 报错“nftables 服务器仅支持直连隧道”——**nftables 模式只允许端口转发隧道**。 |
| `go-backend/internal/http/handler/nftables_runtime.go:116-150` | `validateNftablesTunnelStateTx`（创建隧道时校验 nftables 入口需要 SSH 配置等）。 |
| `go-backend/internal/http/handler/forward_services.go:588` | 构建转发服务：`tunnel.Type == 2` → handler 里加 `"chain": "chains_<tunnelID>"`。 |
| `go-backend/internal/http/handler/forward_services.go:591-594` | `tunnel.Type == 1` 且节点有网卡名 → 服务 metadata 绑定 `"interface"`（端口转发直连出网口绑定）。 |
| `go-backend/internal/http/handler/diagnosis.go:259-270, 439-460, 562` | 诊断工作项按 `switch tunnel.Type`：case 1 为“入口→目标/外网”（端口转发诊断路径）；`:562` 输出文案“端口转发/隧道转发”。 |
| `go-backend/internal/http/handler/tunnel_quality_prober.go:321-345, 465, 507-510` | 质量探测：case 1 只探测入口→公网目标；`tunnelType != 2` 走单入口路径。 |
| `go-backend/internal/http/handler/kernel_protect.go:95-99` | `relayDialerNodeIDs`：type==2 取出口节点，否则（端口转发）取入口节点（中转保护规则用）。 |
| `go-backend/internal/http/handler/kernel_relay.go:53-58` | `relayMode(tunnelType)`：type==2 → `"tunnel"`，否则 `"port"`（中转视图 mode 字段）。 |
| `go-backend/internal/http/handler/kernel_relay.go:128-160` | `relayTarget`：type==2 走出口/本机逻辑，端口转发走节点公网地址。 |
| `go-backend/internal/http/handler/relay_latency.go:137,163` | 中转延迟：type==2 才有链路段与回环短路判断。 |
| `go-backend/internal/http/handler/realm.go:24-45` | `tunnelEngineRealm`、`tunnelIsRealm`、`normalizeTunnelEngine`（`""`/`gost`→`""`，`realm`→`realm`）、`validateRealmTunnelTx`（“realm 引擎仅支持端口转发隧道”，拒绝远程/nftables 节点）。 |

### 1.3 后端：realm 引擎（面板转发引擎的 realm 分支）

| 位置 | 说明 |
|---|---|
| `go-backend/internal/http/handler/realm.go:65-133` | `realmIPHash`/`realmListenAddr`/`realmNodeEndpoints`：从 `forward_port` + 转发规则生成 realm 端点。 |
| `go-backend/internal/http/handler/realm.go:134-167` | `buildRealmApplyPayload`：渲染 realm 内核下发载荷（download/files/args/ports，`inboundId = RealmCounterID`）。 |
| `go-backend/internal/http/handler/realm.go:168-200` | `ensureRealmKernel`：为节点注册/升级 `node_kernel(kernel_type='realm', version=2.9.6)` 记录。 |
| `go-backend/internal/http/handler/realm.go:201-233` | `syncRealmNodes`：逐节点下发 realm 内核 apply（离线容忍、旧 Agent “不支持的内核类型”提示）。 |
| `go-backend/internal/http/handler/realm.go:234-256` | `syncRealmForward`/`controlRealmForward`：转发启停/删除时重渲染 realm，并警告限速不生效。 |
| `go-backend/internal/http/handler/realm.go:258-290` | `switchTunnelEngine`：engine 切换时在 realm 与 Agent 服务间迁移（含端口释放延迟）。 |
| `go-backend/internal/http/handler/realm.go:292-333` | `applyRealmCounters`/`applyRealmCountersTx`：把 Agent 上报的 realm 端口计数器折算成转发流量。 |
| `go-backend/internal/kernel/realm.go:1-123` | realm 内核定义：`TypeRealm="realm"`、`RealmVersion="2.9.6"`、`RealmCounterBase=1<<40`、`realmDownload`（zhboner/realm 三架构 musl + 固定哈希）、`RenderRealm`（TOML 生成）、`RealmCounterID/RealmForwardID`。 |
| `go-backend/internal/kernel/capabilities.go:96-106, 296-306` | 内核能力目录注册 realm（`Relay: true` 字段，注释“runs forwards, not inbounds; installed by the panel itself for realm-engine tunnels”）。 |
| `go-backend/internal/http/handler/kernel.go:342` | 内核安装接口拒绝 `info.Relay`（realm 只能由面板按隧道自动安装）。 |
| `go-backend/internal/http/handler/kernel.go:1535-1543, 1868-1879` | `buildKernelApplyPayloadWith`/`applyKernelWith` 对 `info.Relay` 走 `buildRealmApplyPayload`。 |
| `go-backend/internal/http/handler/kernel.go:2085-2118` | 内核状态上报里把 `RealmForwardID(c.InboundID)` 命中的计数器分流到 `applyRealmCountersTx`。 |
| `go-backend/internal/http/handler/forward_services.go:40-41, 245-246` | 转发服务下发/控制入口：`tunnelIsRealm` → `syncRealmForward`/`controlRealmForward`。 |
| `go-backend/internal/http/handler/forward_mutations.go:142-144, 440-444` | 创建/强删转发时的 realm 重渲染。 |
| `go-backend/internal/http/handler/kernel_relay.go:381-382` | 中转转发创建失败时 realm 多入口重渲染。 |
| `go-backend/internal/http/handler/gh_mirror.go:42-53` | GitHub 镜像白名单含 `"zhboner/realm"`。 |
| `go-backend/internal/http/handler/nftables_traffic.go:103, 303` | 流量记账注释与 `ruleHash` 的 `"realm:"` 前缀兼容（`knownReset`）。 |
| `go-backend/internal/store/repo/repository_nftables.go:228-259` | `ListRealmForwardsByNode`、`ListRealmForwardPortsByUser`（SQL 按 `tunnel.engine='realm'` 过滤）。 |
| `go-backend/internal/store/repo/repository_mutations.go:339-344` | `SetTunnelEngineTx`。 |
| `go-backend/internal/store/repo/repository_tunnels.go:321` | 隧道列表 JSON 映射输出 `engine` 字段。 |
| `go-backend/internal/store/repo/repository_backup.go:824` | 隧道备份 upsert 列清单含 `engine`。 |
| `go-backend/internal/http/handler/federation.go:194-206` | 远程分享“端口”接口创建 **type=1** 隧道（`CreateFederationTunnel(..., 1, ...)`）+ `PeerShareRuntime{Role:"forward"}` —— 高风险连带（§4.1）。 |
| `go-backend/internal/store/repo/repository_federation.go:167-179` | `CreateFederationTunnel` 携带 `tunnelType` 参数写 type 与 chain_tunnel。 |

### 1.4 前端

| 位置 | 说明 |
|---|---|
| `vite-frontend/src/pages/tunnel/types.ts:36, 87-90` | `Tunnel.type` 注释 “1: 端口转发, 2: 隧道转发”；`Tunnel.engine` 注释（`"" = agent forwarder, "realm" = realm`）。 |
| `vite-frontend/src/pages/tunnel/form.ts:107-127` | `createTunnelFormDefaults`：**默认 `type: 1`**、`engine: ""`。 |
| `vite-frontend/src/pages/tunnel/form.ts:186-189` | 校验：type==2 且 forwardMode==nftables → “nftables 服务器仅支持端口转发”。 |
| `vite-frontend/src/pages/tunnel/form.ts:195-213` | 校验：type==2 才要求出口服务器、入口/出口不可重复。 |
| `vite-frontend/src/pages/tunnel/form.ts:218-236` | nftables 入口的单入口/无出口限制。 |
| `vite-frontend/src/pages/tunnel/form.ts:236-246` | `getTunnelTypeDisplay`：case 1 “端口转发”。 |
| `vite-frontend/src/pages/tunnel/tunnel-form-modal.tsx:112-126` | “隧道类型”下拉：`SelectItem key="1">端口转发` / `key="2">隧道转发`（编辑时禁用，`:108-109`）。 |
| `vite-frontend/src/pages/tunnel/tunnel-form-modal.tsx:128-165` | **转发引擎选择（端口转发专属）**：仅 `form.type === 1` 且入口非 nftables 时显示；“面板转发（默认，功能最全）” / “realm（占用低，不支持限速）”两个选项，description 含 realm 自动安装说明（`:133-141`）。 |
| `vite-frontend/src/pages/tunnel/tunnel-form-modal.tsx:241-242, 582-583, 964` | 转发链配置、出口配置、连接偏好仅 `type === 2` 显示。 |
| `vite-frontend/src/pages/tunnel.tsx:119, 152` | `TunnelTypeFilter = "all" | "1" | "2"` 与筛选 state。 |
| `vite-frontend/src/pages/tunnel.tsx:435` | 编辑回填 `engine: tunnel.engine || ""`。 |
| `vite-frontend/src/pages/tunnel.tsx:565-573` | `handleTypeChange`：切到 type 1 时清空 `outNodeId`/`chainNodes`。 |
| `vite-frontend/src/pages/tunnel.tsx:726-730` | 提交 payload：**仅 `type===1` 且非 nftables 才带 `engine`**（type 2 恒 `""`）。 |
| `vite-frontend/src/pages/tunnel.tsx:771, 791-793, 816` | 诊断 start/fallback 文案 `tunnel.type === 1 ? "端口转发" : "隧道转发"`。 |
| `vite-frontend/src/pages/tunnel.tsx:1258-1259, 1314, 1541` | 类型筛选过滤逻辑。 |
| `vite-frontend/src/pages/tunnel.tsx:1558-1561` | “按类型”分组（`groupMode === "type"`）。 |
| `vite-frontend/src/pages/tunnel.tsx:1567-1590` | 徽标：类型徽标 + `tunnel.engine === "realm"` 的 realm 徽标（`:1585-1589`）。 |
| `vite-frontend/src/pages/tunnel.tsx:1528-1535, 1660-1680` | 路由描述与卡片：`tunnel.type !== 2` 只显示入口（`:1529`）；卡片箭头/跳数仅 type===2（`:1674`）。 |
| `vite-frontend/src/pages/tunnel.tsx:1803-1811` | 工具栏“按类型筛选”下拉（“全部类型/隧道转发/端口转发”）。 |
| `vite-frontend/src/pages/tunnel.tsx:2037-2038, 2048-2062` | 详情 sheet：副标题含 `engine === "realm" ? " · realm"`；跳数/出口/连接偏好仅 type===2。 |
| `vite-frontend/src/pages/tunnel/diagnosis.ts:44` | 诊断类型文案 `tunnelType === 1 ? "端口转发" : "隧道转发"`。 |
| `vite-frontend/src/pages/tunnel/diagnosis-modal.tsx:78-80` | 诊断弹窗标题同分支。 |
| `vite-frontend/src/pages/relay.tsx:567, 570, 669-670` | 中转线视图：隧道名 fallback `t("端口转发")`；mode 徽标 `"tunnel" ? 隧道 : 端口`。 |
| `vite-frontend/src/pages/inbound/relay-modal.tsx:50, 68, 396, 486` | 中转弹窗：type===2 出口校验；`relayRoute` 返回“端口转发”；提示文案“创建以中转机为入口的端口转发或隧道转发”。 |
| `vite-frontend/src/pages/inbound/kernel-panel.tsx:102-108, 171-176, 385, 744-753, 872-876` | 内核面板对 relay 内核（realm）的展示：图标、名称后缀“（转发引擎）”、隐藏“换版本”、安装下拉过滤 `!k.relay`。 |
| `vite-frontend/src/api/types.ts:35, 302` | Tunnel 相关 API 类型的 `engine?: string`。 |
| `vite-frontend/src/api/types.ts:536-537` | `KernelInfo.relay` 字段（“Runs realm-engine tunnel forwards; installed by the panel itself”）。 |
| `vite-frontend/src/pages/forward/save-recovery.ts:9-25, 74, 106` | 转发/中转保存失败的轮询恢复逻辑，注释明确为 **realm 整体重启导致连接丢失** 而设计（realm 移除后该逻辑可简化，但代理超时兜底仍有用 → 修改项）。 |
| `vite-frontend/src/i18n/en.ts:702` | `转发引擎: "Relay Engine"`（realm 引擎专属词条，其余“端口转发/隧道转发”是硬编码中文或 zh-CN key 直用，无 en 词条）。 |
| `vite-frontend/src/status-theme/` | 无任何隧道类型/realm 引用（已 grep 确认）。 |

### 1.5 Agent 侧（/tmp/elyra-agent/go-gost）

| 位置 | 说明 |
|---|---|
| `go-gost/x/kernel/types.go:156-186` | `adapters["realm"]`（versionArgs `-v`、fixFile `realmFixFile`）；`realmFixFile`：主机无 IPv6 socket 时把 `[::]:` 监听改成 `0.0.0.0:`。 |
| `go-gost/x/kernel/kernel_test.go:637-652` | `TestRealmFixFileWithoutIPv6`（realm 专属单测）。 |
| `go-gost/x/kernel/manager.go` | 内核 apply 全通用（按 `req.Type` 下载/安装/托管），**没有**端口转发/面板转发专属命令或配置。 |
| `go-gost/x/internal/secure/`, `x/dialer/secure/`, `x/listener/secure/` | 注释里的 “PortForwardGo-compatible protocol” 是 **Secure/SecureX 隧道转发协议**，与端口转发隧道类型无关 → **保留**（边界）。 |
| `install.sh` | 不下载 realm（realm 由面板按需下发 download URL）。 |
| `go-gost/x/socket/tuning.go:151` | “内核转发（nftables 端口转发）”为**节点 nftables 模式**的内核参数文案 → 保留/视 nftables 决策处理。 |

### 1.6 数据库 / 测试

- **表/字段（受影响）**：
  - `tunnel.type`（旧行 type=1 及其 engine='realm'）、`tunnel.engine`（列可删，SQLite 旧库遗留列无害；无兼容原则直接删列或弃置）。
  - `node_kernel`：`kernel_type='realm'` 的行（realm 内核记录）。
  - `forward` / `forward_port`：挂在 type=1 隧道上的转发规则与端口。
  - `chain_tunnel`：type=1 隧道的入口行（chain_type=1）。
  - `node_inbound_relay`：挂在 type=1 隧道上的中转（relay）记录。
  - `peer_share_runtime` / `federation_tunnel_binding`：远程分享端口（Role "forward"）相关。
  - `tunnel.engine` 列无专门迁移代码：SQLite 靠 `prepareSQLiteLegacyColumns`（`repository_migrations.go:64-95`）自动补新列，不删旧列；删除 model 字段不影响旧库，但需考虑备份恢复（`TunnelBackup`）与新库结构一致。
- **测试引用**：
  - realm 专属：`go-backend/internal/http/handler/realm_test.go`（289 行）、`go-backend/internal/kernel/realm_test.go`（63 行）、Agent `x/kernel/kernel_test.go:637-652`。
  - type=1 夹具/用例：`tests/contract/flow_upload_batch_contract_test.go:27`、`tests/contract/tunnel_metrics_ingestion_contract_test.go:37`、`internal/http/handler/tunnel_probe_target_api_test.go:19,54,83,121,155,183`、`internal/http/handler/flow_ownership_test.go:13`、`internal/http/handler/forward_proxy_protocol_test.go:22,69`、`internal/http/handler/flow_upload_batch_test.go:74`、`internal/store/repo/repository_traffic_limit_test.go:23`。
  - realm 相关用例：`internal/http/handler/counter_order_test.go`（RealmCounterID 排序）、`internal/http/handler/nftables_traffic_test.go`（realm hash 前缀记账）。
  - 其余契约测试大多已是 type=2（如 `tunnel_create_contract_test.go:41,100`、`forward_sync_failure_contract_test.go:201`），仅需少量夹具调整。

---

## 2. 删除项

### 2.1 前端（vite-frontend）
1. `tunnel-form-modal.tsx:112-126`：类型下拉整体删除（或固定为 type 2 隐藏），删除 `key="1"` 选项；`:89` “隧道类型不可修改”提示可改为纯文案或删除。
2. `tunnel-form-modal.tsx:128-165`：转发引擎 Select 整段删除（面板转发/realm 选项、realm description）。
3. `tunnel.tsx`：`TunnelTypeFilter`(:119)、`typeFilter` state(:152)、筛选 UI(:1803-1811)、过滤逻辑(:1258-1259)、分组方式“按类型”(:1558-1561 及 toolbar 选项)、`handleTypeChange`(:565-573) 或简化、`getTunnelTypeDisplay` case 1、realm 徽标(:1585-1589)、详情 sheet 的 realm 后缀(:2037-2038)、诊断文案三分支(:771,791-793,816)、卡片/描述中 `type !== 2` 分支(:1529, 1674, 2049, 2061) 简化。
4. `tunnel.tsx:726-730`：payload 的 engine 三目逻辑删除（不再提交 engine）。
5. `form.ts`：默认 `type: 1` → 2(:107-127)；`getTunnelTypeDisplay` case 1(:236-246)；校验里“nftables 服务器仅支持端口转发”文案(:186-189)改为仅类型 2 语境或删除 nftables 相关（视 §4.2 决策）。
6. `types.ts:36, 87-90`：`type` 注释与 `engine` 字段删除。
7. `diagnosis.ts:44`、`diagnosis-modal.tsx:78-80`：类型文案分支删除。
8. `relay.tsx:567,570,669-670`：fallback 文案与 mode 徽标改为恒定“隧道”。
9. `inbound/relay-modal.tsx:50,68,396,486`：端口转发文案与分支删除。
10. `kernel-panel.tsx:102-108,171-176,385,744-753,872-876`：relay 内核展示分支、`kernelIcon` isRelay 参数、安装过滤 `!k.relay` 删除。
11. `api/types.ts:35,302,536-537`：`engine`、`KernelInfo.relay` 字段删除。
12. `forward/save-recovery.ts`：realm 注释与依赖 realm 重启的轮询文案更新（逻辑可保留作代理超时兜底，见修改项）。
13. `i18n/en.ts:702`：“转发引擎”词条删除。

### 2.2 后端（go-backend）
1. `internal/http/handler/realm.go`：**整文件删除**（334 行）。
2. `internal/kernel/realm.go`：**整文件删除**（123 行）。
3. `internal/kernel/capabilities.go:296-306`：realm 目录项删除；`:96-106` 的 `Info.Relay` 字段与注释删除（如全仓无其它 relay 内核）。
4. `tunnel_mutations.go`：engine normalize/validate 调用(:103-110, 446-456)、`switchTunnelEngine`(:629-642)、`tunnelForwardRuntimeNeedsSync` 的 type 参数简化、type==1 远程入口 CreateTunnel 分支(:120-160，**需与 federation 决策联动**)、`cleanupTunnelRuntime` 的 `Type != 2` 短路、`:723` realm 分支。
5. `model.go`：`Tunnel.Engine`(:334-338) 删除；`TunnelBackup.Engine`(:831) 删除；`Tunnel.Type` 保留但语义固定为 2（或加常量）。
6. `repository_mutations.go:339-344`（SetTunnelEngineTx）、`repository_tunnels.go:321`（engine 映射）、`repository_backup.go:824`（备份列清单）删除。
7. `repository_nftables.go:228-259`：`ListRealmForwardsByNode`、`ListRealmForwardPortsByUser` 删除。
8. `forward_services.go:40-41, 245-246`：realm 分流删除；`:591-594` type==1 的 interface 绑定分支删除。
9. `forward_mutations.go:142-144, 440-444`：realm 重渲染删除。
10. `kernel.go:342`（Relay 拦截）、`:1535-1543`、`:1868-1879`、`:2085-2118`（realm 计数器分流）删除。
11. `kernel_relay.go:381-382`、`gh_mirror.go:49`、`nftables_traffic.go:303`（realm hash 前缀）删除。
12. `diagnosis.go:259-270, 439-460, 562`：case 1 与文案分支删除。
13. `tunnel_quality_prober.go:321-345, 507-510`：case 1 与 `tunnelType != 2` 分支删除。
14. `kernel_protect.go:95-99`、`kernel_relay.go:53-58, 128-160`、`relay_latency.go:137, 163`：type 分支简化为恒定 type-2 语义。
15. `tunnel_state.go:318-321`、`tunnel_runtime.go:34-38`：`Type != 2` 短路删除（恒 type 2）。
16. `tunnel_mutations.go:52`：创建默认 `type` 改为 2，并拒绝 type != 2（或直接忽略入参）。

### 2.3 Agent（/tmp/elyra-agent）
1. `go-gost/x/kernel/types.go:156-186`：`adapters["realm"]` 与 `realmFixFile` 删除。
2. `go-gost/x/kernel/kernel_test.go:637-652`：`TestRealmFixFileWithoutIPv6` 删除。

---

## 3. 修改项

1. **前端表单/列表固定为隧道转发**：删除类型选择后，表单校验（form.ts）直接按 type 2 逻辑；`createTunnelFormDefaults` 默认 type 2；列表分组/筛选去掉类型维度（保留按入口分组）。
2. **中转（relay）功能改造成仅隧道转发**：`relayMode` 恒 `"tunnel"`、`relayTarget` 只走 type-2 路径、`relayDialerNodeIDs` 恒出口节点；前端 `relay.tsx`/`relay-modal.tsx` 文案与徽标改为固定“隧道”。
3. **诊断/质量探测**：删除“入口→目标/外网”的端口转发探测路径，保留隧道链路探测。
4. **转发服务构建**：删除 type==1 的 `interface` 绑定分支（`forward_services.go:591-594`），type==2 的 chain 分支可保留或去条件化。
5. **save-recovery.ts**：保留“请求丢失后轮询确认”逻辑（对代理 502/超时仍有价值），但删除/改写 realm 相关注释与场景说明。
6. **备份兼容**：`TunnelBackup` 去掉 `Type` 的 1 值分支与 `Engine` 字段；旧备份文件导入时忽略 engine、type 强制 2。
7. **DB 清理（无兼容原则，直接删）**：迁移/清理脚本删除——
   - `tunnel WHERE type = 1`（连带：`forward`、`forward_port`、`chain_tunnel`、`node_inbound_relay` 中 tunnel_id 属于已删隧道的行）；
   - `node_kernel WHERE kernel_type = 'realm'`；
   - 若删列：`tunnel.engine`（SQLite `ALTER TABLE DROP COLUMN` 需注意版本，或保留弃置列）；
   - `peer_share_runtime WHERE role = 'forward'`（视 §4.1 决策）。
8. **测试夹具**：type=1 夹具统一改为 type=2（`flow_upload_batch_contract_test.go:27`、`tunnel_metrics_ingestion_contract_test.go:37`、`tunnel_probe_target_api_test.go`、`flow_ownership_test.go:13`、`forward_proxy_protocol_test.go:22,69`、`flow_upload_batch_test.go:74`、`repository_traffic_limit_test.go:23`）；删除 realm 专属测试；`counter_order_test.go`、`nftables_traffic_test.go` 删除 realm 用例。

---

## 4. 保留项（边界：名字相近但不能删）

| 项 | 为什么保留 |
|---|---|
| **`forward` / `forward_port` 表与转发规则全套逻辑** | 这是隧道之上的“转发规则”（入口端口→目标地址），隧道转发同样依赖它；剥离的是“端口转发隧道类型”，不是转发规则。 |
| **`chain_tunnel` 的 chainType 1/2/3（入口/链/出口）** | 隧道转发的核心结构（`node/format.ts:38-45`、`panel-sharing.tsx:425` 等都是链路展示），与端口转发类型无关。 |
| **节点 `forward_mode`（agent / nftables）字段本身** | 它是节点级维度，取值只有 `agent`/`nftables`（`defaultNodeForwardMode`，见 `node_mutations.go:638-648`），**字面上不含**“端口转发/面板转发/realm”。但 nftables 模式目前只对 type=1 隧道开放（§4.2 决策点）。 |
| **入站 `relayOnly` 标志与中转（relay）功能** | `relayOnly` 是入站级“中转专用”属性（`kernel.go:106-107`、`kernel_external.go:63`），与隧道类型无关；中转功能本身保留、仅去掉端口转发模式。 |
| **订阅链路 `ChainRelay` / `ChainLanding`** | 订阅（sing-box/Clash 模板）的中转/落地分组（`subscription.go:44-59`），与隧道 type 无关。 |
| **Secure/SecureX（PortForwardGo 兼容）协议** | Agent `x/internal/secure` 等的 “PortForwardGo” 指**隧道转发协议**，不是“端口转发”类型；名称相似，必须保留。 |
| **sing-box/xray/snell/mieru 内核与渲染** | 只渲染入站（订阅），无端口转发分支（已核实 `internal/kernel/render_singbox.go` 等无 `tunnel.Type` 引用），与本次剥离无交集。 |
| **nftables 节点模式的流量统计/内核参数**（若保留 nftables） | `repository_nft_counter.go`、`nftables_traffic.go`、Agent `nft.go`/`tuning.go` 属于节点转发模式，只有 nftables 模式对隧道的作用点（`validateNftablesForwardRequest`）需随决策处理。 |
| **普通“端口”字段（`forward_port.port`、出口端口等）** | 隧道转发的监听端口与出口端口分配逻辑，与“端口转发类型”无关。 |
| **“面板转发”字样本身** | 仅作为引擎选项 UI 文案存在（`tunnel-form-modal.tsx:158`），随引擎选项一并删除，无独立逻辑。 |

---

## 4.5 已拍板决策(2026-12-05)

1. **远程分享「端口」能力:直接移除**(项目暂不对外分发):
   - 后端:`federation.go` 的分享端口建 type=1 隧道流程、`tunnel_mutations.go:120-160`
     远程入口 CreateTunnel 分支、`PeerShareRuntime{Role:"forward"}`、
     `bindPeerShareForwardRuntimeServices` 全部删除;`peer_share_runtime WHERE
     role='forward'` 数据清理;
   - 前端:面板共享(panel-sharing)相关的「分享端口」UI/入口/展示全部删除;
   - 连带:§2.2 与 §3 中与 federation/peer-share 转发运行时相关的删除项一并执行。
2. **节点 nftables 转发模式:连带移除**(剥离后该模式无隧道可用),具体范围:
   - **后端校验**:`validateNftablesForwardRequest`(nftables_runtime.go:73-92,
     "仅支持直连隧道/单入口/IP 目标"三限制)+ `sshConfigFromModel` SSH 配置完整性
     校验;转发规则创建/更新调用点(nftables_runtime.go:177)删除;
   - **后端流量统计**:`nftables_traffic.go`(402 行)整套——定时任务
     `runNftablesTrafficCollectJob`(jobs.go 注册)、`collectNftablesNodeTraffic`
     (SSH 登录节点执行 `nft list counters`)、`accountForwardCounterSamples(Ordered)`
     (计数折算进转发规则流量)、`nftablesManager`、`repository_nft_counter`、
     流量上报批次中的 nftables 样本路径;
   - **SSH 配置**:`node_ssh_config` 表/模型、节点设置 SSH 配置 UI、面板侧 SSH
     客户端与 runtimes(nft 命令生成/执行);
   - 节点 `forward_mode` 的 nftables 分支与校验;
   - Agent:`go-gost/x` 的 nft 适配(nft.go/tuning 等 nftables 相关代码);
   - 前端:节点表单/设置的 nftables 模式选项、相关文案;
   - DB:`node.forward_mode='nftables'` 行归一化为 `agent`;`legacy_nft_tables` 清理;
   - 效果:节点流量统计只剩 Agent 上报一条主路径(本就是主路径)。
   - 保留:节点 `forward_mode` 字段本身(取值只剩 agent,语义简化)。

## 5. 风险与验证清单

### 5.1 高风险点（需产品/技术决策后再动手）

1. **远程分享“端口”依赖 type=1 隧道（federation）**：`federation.go:194` 给每个分享端口建 `type=1` 隧道；消费侧 `tunnel_mutations.go:120-160` 对远程入口 + type 1 调对方 `CreateTunnel`。剥离 type 1 会**直接废掉远程分享端口能力**，需决策：改用 type-2 隧道重建该流程，或移除“分享端口”功能（连带 `PeerShareRuntime{Role:"forward"}`、`bindPeerShareForwardRuntimeServices` 等）。
2. **节点 nftables 转发模式与 type-1 强耦合**：`validateNftablesForwardRequest`（nftables_runtime.go:77）只允许 type=1 隧道；前端校验（form.ts:186-189）同样禁止 type 2。剥离后 nftables 节点模式将**没有任何隧道可用**。需决策：A) 连带移除节点 nftables 模式（涉及 Agent `nft.go`、SSH 配置、`nftables_traffic.go`、节点设置 UI、`forward_mode` 列），或 B) 保留字段但隧道层面失效（可能产生悬空配置与用户困惑）。
3. **中转历史数据**：已有挂在 type-1 隧道上的 `node_inbound_relay` 会随隧道级联删除，注意中转延迟/分享链接（`shareEntry`）是否引用这些记录。
4. **Agent 兼容与残留**：面板停止下发 realm 后，节点上已安装的 realm 二进制与进程不会被自动卸载（Agent 只在 apply 时托管）；需在清理脚本里对 `node_kernel(kernel_type='realm')` 行做强制删除/通知 Agent 卸载，避免孤进程占用端口。Agent 侧 realm 支持可保留一代（不必强制升级节点），但删除后旧面板回滚会报“不支持的内核类型”。
5. **默认值陷阱**：创建接口 `asInt(req["type"], 1)`（tunnel_mutations.go:52）默认是 1；前端默认也是 1（form.ts:112）。若只删 UI 不删后端默认，API 调用方不传 type 时仍会建出 type=1 —— 必须把默认值改为 2 并拒绝 1。
6. **备份/恢复**：`TunnelBackup` 含 type/engine；旧备份文件恢复时会重新写入 type=1 行，需在恢复路径做过滤/归一化。

### 5.2 全仓 grep 关键字（完成度验证）

- `端口转发`（预期仅剩：nftables 相关文案视决策、文档）
- `面板转发`（预期 0）
- `realm`（大小写不敏感；预期 0，排除无关的 SSH/SOCKS auth realm 与历史文档）
- `zhboner`、`RealmVersion`、`TypeRealm`、`RealmCounterID`、`RealmForwardID`、`tunnelEngineRealm`、`tunnelIsRealm`、`normalizeTunnelEngine`、`syncRealmNodes`、`ensureRealmKernel`（预期 0）
- `engine` / `Engine`（预期仅剩非隧道含义，如节点主机信息 `HostCPUName` 之外的合法字段需逐项核对）
- `type === 1` / `Type == 1` / `typeVal == 1` / `Type: 1` / `"type": 1` / `type: 1`（预期 0，`chainType` 除外）
- `TunnelTypeFilter`、`getTunnelTypeDisplay`、`tunnelType === 1`（预期 0）
- `relayMode`、`mode: "port"`、`relayDialerNodeIDs`（预期简化为恒定 tunnel）
- `KernelInfo.relay` / `relay?: boolean`（预期 0；注意区分入站 `relayOnly`、订阅 `ChainRelay`，两者保留）

### 5.3 测试范围

- `(cd go-backend && go test ./...)`（含 tests/contract；重点回归：tunnel create/update、forward 同步、诊断、质量探测、relay、federation、flow 上传、备份恢复）。
- 需删除：`internal/http/handler/realm_test.go`、`internal/kernel/realm_test.go`；需改夹具：§3.8 所列 7 个 type=1 夹具文件；需删用例：`counter_order_test.go`、`nftables_traffic_test.go` 的 realm 部分。
- Agent：`(cd /tmp/elyra-agent/go-gost && go build ./... && go test ./x/kernel/...)`，删除 `TestRealmFixFileWithoutIPv6`。
- 前端：`(cd vite-frontend && pnpm run lint && pnpm run build)`（无单测设施）。
- 手工验证清单：
  1. 新建隧道不再出现类型/引擎选择，直接建 type 2 隧道成功；
  2. 转发规则在隧道转发上创建/启停/删除正常，无 realm/nftables 分支报错；
  3. 中转（relay）创建/删除/延迟探测正常，视图只显示“隧道”；
  4. 隧道诊断/质量探测走链路路径，不再出现“入口→外网”单项；
  5. 旧库升级：type=1 隧道及其转发/中转/内核行被清理，面板启动无迁移报错；
  6. 节点内核面板不再出现 realm 条目；
  7. 备份/恢复：含 engine/type=1 的旧备份恢复后归一化为 type 2、无 realm 记录。
