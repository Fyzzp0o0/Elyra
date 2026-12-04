# Elyra 5.0 计划(详细版 · 无兼容原则)

> 状态:**已全部完成**(5.0.0/5.0.1/5.0.2 发布);§3 升级守护进程移入
> [后续优化计划](elyra-next-optimization-plan.md) #3。
> 原则:项目处于内测,机器后续**全新部署**——**不做任何新旧版本迁移、不做旧值兼容、
> 不留旧名读取**;所有旧标识直接替换为 Elyra,旧代码直接删除。
> 品牌素材:`Elyra.jpeg`(用户本机下载目录)——**待提供文件**。

---

## 0. 总原则

1. 直接替换,不留兼容层:旧环境变量/表名/键名/协议标识一律改成 Elyra 并删除旧值;
2. 全新部署目标:改完即"干净基线",不写迁移脚本;
3. 正确率第一:每类改动列全位置,改完跑 §5 的验证清单。

---

## 1. 主题系统删除 + 新默认主题(游鱼 × 陶纸完全体)

### 1.1 删除旧主题系统(整个 themes/*)

| 文件 | 动作 |
|---|---|
| `vite-frontend/src/themes/registry.ts` | 删除(主题注册/令牌注入/`flyx:theme`、`flyx:active-theme` 键) |
| `vite-frontend/src/themes/context.tsx` | 删除 |
| `vite-frontend/src/themes/loader.ts` | 删除 |
| `vite-frontend/src/themes/default/index.ts` | 删除(色板已在 globals.css) |
| `vite-frontend/src/themes/example-cyberpunk/` | 删除 |
| `vite-frontend/src/shadcn-bridge/heroui/use-theme.tsx` | 删除,消费点改新模式工具 |
| `vite-frontend/src/components/theme-settings.tsx` | 重写:只保留「亮色/暗色/跟随系统」三按钮(不再走主题包),删除主题网格与重置按钮 |

### 1.2 新模式开关(纯 class,无主题包)

- 新增 `vite-frontend/src/utils/theme-mode.ts`:
  `light/dark/system` 三态存 `elyra:theme`;`applyMode()` = 切换 `<html class="dark">` +
  监听系统偏好;提供 `useThemeMode()` hook(返回 mode/effectiveMode/setMode);
- 替换全部 `useThemeContext` 消费点:
  `pond-backdrop.tsx`(鱼塘深浅)、`theme-settings.tsx`、状态页 `main.tsx`/`ui.tsx`(ThemeToggle)、
  双入口首屏脚本 `index.html:93,119` 与 `status-theme/index.html:19`(读 `elyra:theme`);

### 1.3 新默认主题 = 已就位的完全体(不动,仅确认)

- 陶纸色板(globals.css `:root`/`.dark` 全套暖米白/暖炭灰/陶土橙)——4.3.10 已就位;
- 衬线标题 + 纸张颗粒噪点——4.3.10 已就位;
- 锦鲤池塘引擎(ascii-pond,全窗口游鱼 + 探针页)——4.3.9/4.3.10 已就位;
- **结果:解耦完成后,全站只有这一套主题,无选择器。**

---

## 2. flyx 标签全面清除(无兼容,逐项精确)

### 2.1 环境变量 / 版本(面板侧)

| 位置 | 现在 | 改为 |
|---|---|---|
| `go-backend/internal/config/identity.go` | IdentityEnv 新旧名兼容链 + FLYX 注释 | **只读 ELYRA_*;删除 FLYX/FLVX/FLUX 名**;调用点同步 |
| `passkey.go:49` | `IdentityEnv("FLYX_WEBAUTHN_ORIGIN","FLVX_WEBAUTHN_ORIGIN")` | `os.Getenv("ELYRA_WEBAUTHN_ORIGIN")` |
| `gist_backup.go:67` | `IdentityEnv("FLYX_GIST_API_BASE","FLVX_GIST_API_BASE")` | `ELYRA_GIST_API_BASE` |
| `system_upgrade.go:147,429` | 版本循环含 FLYX_VERSION/FLUX_VERSION | **只读写 `ELYRA_VERSION`**;删旧键 |
| `panel_install.sh:94-100` | resolve_version 三档 | 只读 `ELYRA_VERSION`(外加 PINNED) |
| `panel_install.sh:534,675,695` | upsert/读/写 FLYX_VERSION | 全部改 `ELYRA_VERSION` |
| `panel_install.sh:914-918` | `FLYX_WEBAUTHN_ORIGIN` | `ELYRA_WEBAUTHN_ORIGIN` |
| `system_upgrade.go:26` | `panelServiceUnitEnv="FLYX_PANEL_SERVICE"` | `ELYRA_PANEL_SERVICE` |
| `system_upgrade.go:30-31` | `legacyPanelDeployDir=/opt/flyx-panel`、`legacyPanelServiceUnit=flyx-panel` | **删除**;默认即 `/opt/elyra-panel`/`elyra-panel`,删 legacy 探测逻辑 |
| `.github/workflows/ci-build.yml:148-154,175` | PG 测试库 `flyx_test`、`FLYX_POSTGRES_TEST_DSN` | `elyra_test`、`ELYRA_POSTGRES_TEST_DSN` |
| 测试引用:postgres_node_id_repair_contract_test.go:23、repository_traffic_postgres_helpers_test.go:14、contract/passkey_test:58-149、config/identity_test.go 全部、project_identity_test.go、system_upgrade_test.go 内 FLYX_VERSION 断言 | — | 同步改 `ELYRA_*` |

### 2.2 环境变量(Agent 侧)

| 位置 | 改为 |
|---|---|
| `go-gost/config.go:46,52,57-58` | `ELYRA_AGENT_ADDR` / `ELYRA_AGENT_SECRET`(删 FLUX 别名与报错文案) |
| `go-gost/main.go:129` | 文案改 ELYRA_AGENT_ADDR |
| `install.sh` resolve_version | 只读 `ELYRA_AGENT_VERSION`(删 FLYX/FLUX 档) |

### 2.3 nftables 表名(面板 + Agent,全新部署无迁移)

| 位置 | 改为 |
|---|---|
| 面板 `runtime/nftables/renderer.go:22,45,83` | 表 `elyra`、注释 `elyra masquerade`、规则命名 `elyra forward:%d` |
| `runtime/nftables/quota.go:12,36,38,62` | `elyra_quota` |
| `runtime/nftables/runner.go:30,44,48,63-71,86,100` | `elyra_capability_*`、mktemp `elyra-nft-*`、selectTable 只认 `elyra`(删 flyx/flvx/legacy 逻辑) |
| `runtime/nftables/collector.go:20,67` | 只解析 `elyra` 表(删 flvx) |
| `runtime/nftables/types.go:46` + `store/model/model.go:252-254` + `store/repo/repository.go:205,336-343` | 删 LegacyNftTables 字段与旧名种子迁移逻辑(默认种子直接 Elyra) |
| Agent `go-gost/x/kernel/nft.go:22-23,358,514` | `elyra_kernel`(删 legacyNftTable) |
| 全部 nftables 相关测试(面板 renderer/runner/collector/quota/identity/manager/repository_nftables 测试 + handler/nftables_runtime_test + agent x/kernel 测试) | 断言同步改 `elyra` |

### 2.4 前端 storage 键(全部改新名,删旧键)

| 键 | 位置 | 改为 |
|---|---|---|
| `flyx:theme` / `flyx:active-theme` | themes/registry.ts:27-28、context.tsx:125(随 §1 删除);index.html:93,119;status-theme/index.html:19 | `elyra:theme`(随 §1.2 重写) |
| `flyx_locale` | i18n/index.ts:7 | `elyra_locale` |
| `flyx_github_state` | utils/github-login.ts:8 | `elyra_github_state` |
| `flyx_chunk_reload` | components/error-boundary.tsx:24,28 | `elyra_chunk_reload` |
| `flyx-status:view` | status-theme/status-page.tsx:43 | `elyra-status:view` |
| `flyx_relay_tab` | pages/relay.tsx:46 | `elyra_relay_tab` |
| `flyx_sub_view` / `flyx_sub_collapsed` | pages/subscription.tsx:1616-1617 | `elyra_sub_*` |
| `flyx_login_rows_*` | pages/profile.tsx:154 | `elyra_login_rows_*` |
| `flyx_inbound_group_by` / `flyx_inbound_collapsed` | pages/inbound/group.tsx:8-9 | `elyra_inbound_*` |
| `flyx_inbound_tab` | pages/inbound.tsx:120 | `elyra_inbound_tab` |
| `flyx_node_tab` | pages/node-hub.tsx:22 | `elyra_node_tab` |
| `identity-storage.ts:3`(flyx→flvx 旧迁移) | 删除整个旧迁移逻辑 |

### 2.5 状态页协议字段

| 位置 | 改为 |
|---|---|
| `statustheme/theme.go:29,61-62,112-114` | JSON 字段 `apiVersion`;报错文案 Elyra;删除 flyxApi 兼容 |
| `statustheme/builtin/theme.json:6-8` | author Elyra Team、url Fyzzp0o0/Elyra、`apiVersion: 1` |
| `vite-frontend/src/api/index.ts:1656`、`status-theme/ui.tsx:381` 注释 | 类型与注释改 `apiVersion` |
| theme_test.go / status_theme_test.go 的 `flyxApi` 夹具 | 改 `apiVersion` |

### 2.6 内核协议内部标识(全新部署,直接改)

| 标识 | 位置 | 改为 |
|---|---|---|
| `u%d@flyx` | kernel/users.go:20 | `u%d@elyra` |
| `flyx:ss2022:` | kernel/users.go:106 | `elyra:ss2022:` |
| `flyx-u%d` | kernel/users.go:224 | `elyra-u%d` |
| `flyx-ipv4/ipv6-resolver` | kernel/egress.go:16-17 | `elyra-ipv4/ipv6-resolver` |
| `flyx-local-resolver` | kernel/render_singbox.go:45 | `elyra-local-resolver` |
| 测试夹具 `username:"flyx"` | kernel/testdata/singbox-acme.golden.json:43、kernel_test.go:536,598 | `elyra` |
| egress/chain/split/users/render_singbox_dns 测试中的 flyx tag 断言 | 全部 | 改 `elyra-*` |

### 2.7 备份/导入格式标识

| 位置 | 改为 |
|---|---|
| `gist_backup.go:48` | `gistFileName = "elyra-backup.json"` |
| `gist_backup.go:89` | `Format string \`json:"flyx"\`` → `json:"elyra"` |
| 前端 `forward/types.ts:116`、`forward/import-export.tsx:256,296,339`、`forward.tsx:368` | ImportFormat `"flyx"` → `"elyra"`(旧导出文件不复用) |

### 2.8 服务名 / 脚本 / 模板 / 配置

| 位置 | 改为 |
|---|---|
| `panel_install.sh` | 全部 elyra 名已就位 ✓;§2.1 环境变量项处理;`flyx-frontend.tar.gz` 回退逻辑(469-472)删除 |
| `.github/ISSUE_TEMPLATE/bug_report.yml:8,87-88`、`config.yml:4,7,10` | FLYX 链接/`journalctl -u flyx-panel` 示例 → Elyra |
| `.github/scripts/release-notes.sh:7-8,56` | 示例仓库与资产名 → Elyra |
| `release-panel.yml:160-172,261-264` | **删除 flyx-frontend 双名副本**(5.0 起只发 elyra 名);`system_upgrade.go:222,834` 的 legacyFrontendAssetName 回退逻辑删除 |
| `vite-frontend/vite.config.ts:17-19,53` | PWA name/short_name/description → Elyra;`VITE_BASE=/flyx/demo/` 注释删 |
| `vite-frontend/vite.status-theme.config.ts:11,32` | `FLYX_BACKEND` → `ELYRA_BACKEND` |
| `vite-frontend/package-lock.json:2,8` | `"name": "flyx"` → `elyra-frontend`(重新生成 lock) |
| `skills/elyra-api/package.json:16`、`install.cjs:19,41`、`install.test.cjs:9,27-30` | author → Elyra Team;删 `@flvx/skill-api`/`flvx-api` 旧包迁移逻辑 |
| `gh_mirror.go:66` | `legacyGithubRepos = ["seren233/flyx"]` **删除** |
| `gh_mirror.go:337` | 缓存目录 `flyx-github-cache` → `elyra-github-cache` |
| `i18n/en.ts:682-685` | flyx-agent/flux_agent 文案 → elyra-agent |
| `upgrade.go:27,33` | 默认仓库常量 `Fyzzp0o0/RePanel` → `Fyzzp0o0/Elyra` / `Fyzzp0o0/Elyra-agent`(CI 已注入,默认值也该干净) |
| `AGENTS.md` | 结构描述同步 |

### 2.9 Agent 仓库残留

| 位置 | 改为 |
|---|---|
| `go-gost/x/identity/identity.go:9,25` | `AgentName="elyra-agent"`、默认路径 `/etc/elyra-agent`(删 flyx-agent 默认) |
| `install.sh:58-90`(legacy flux_agent/flyx-agent 检测与迁移提示)+ 73-79 | **删除旧部署检测逻辑**(全新部署,不再认旧目录);flyx-agent 软链逻辑删除 |
| `test-install-scripts-alpine.sh`(flyx-agent 测试路径)+ `test-install-scripts-proxy.sh` 残留 | 全部改 elyra-agent |
| `install.sh:218-219` | FLYX_VERSION 读链删除(§2.2) |

### 2.10 保留不改(明确豁免)

- `docs/`、`dev-notes/` 历史文档(历史记录,不改写);
- LICENSE/NOTICE 中的历史品牌链(法律文本);
- 旧仓库 `RePanel` 的 git 历史(不可改)。

---

## 3. 升级守护进程(guardd 等价物)

- 新增常驻守护 `elyra-guardd`(systemd 单元):升级由守护执行,面板全程在线;
- 状态协议:`/run/elyra-guard/guard.sock`(unix socket)+ 状态文件;
- 面板自升级改为"面板下发任务 → 守护下载/校验/切换/重启面板 → 全程报进度";
- 守护自身升级与故障回退;参考 MMWX `mmwx-guardd-master`。

---

## 4. 品牌 logo / favicon

- 素材:`Elyra.jpeg`(用户本机下载目录)——**待提供文件**;
- 处理:多尺寸压缩 → `favicon.ico/png` + 登录页/侧栏 BrandLogo + 状态页 logo;
- 生成物入 `vite-frontend/public/`,品牌配置(app_logo/app_favicon)默认值同步。

---

## 5. 实施顺序与验证(正确率保证)

| 阶段 | 内容 | 验证 |
|---|---|---|
| S1 | §1 主题系统删除 + 新模式开关 | 三模式切换/探针页/鱼塘深浅/无控制台报错;`grep -rn "useThemeContext\|themes/"` 为空 |
| S2 | §2.1/2.2/2.7/2.8 环境变量、格式标识、模板、资产名 | 全新装机:安装/升级/备份/Gist/Passkey 全功能 |
| S3 | §2.3 nftables 表名(双仓) | 新装机:转发/限速/流量计数正确,`nft list table inet elyra` |
| S4 | §2.4 storage 键 + §2.5 flyxApi + §2.6 内核标识 + §2.9 agent | 新装机全链路(入站/内核/订阅/代理)正常;Agent 全绿 |
| S5 | §3 升级守护进程 | 测试机:升级全程面板在线、进度连续 |
| S6 | §4 品牌资产(待素材) | 各入口展示一致 |
| S7 | 全仓复查:`grep -rn "flyx\|FLYX\|flvx\|FLVX\|FLUX\|flux"` 仅剩历史文档/法律文本 | 逐条核对注释 |
| S8 | 双仓全量测试 + CI 绿 → 一次性发 5.0(面板)与 Agent 新主版本 | Release 资产全新 |
