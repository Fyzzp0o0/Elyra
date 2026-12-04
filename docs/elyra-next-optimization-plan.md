# Elyra 后续优化计划(详细版)

> 创建:2026-12-05。原则:先文档后实施,按顺序逐项完成,每项单独提交+验证;
> 版本纪律:小功能 → patch,主要功能 → minor,大重构 → major;批量发版。

## 执行顺序总览

| # | 项 | 预期版本 |
|---|---|---|
| 1 | 状态页主题系统处置 + 死代码清理 | 5.1.1 |
| 2 | 文档归档(5.0 标记完成、5.1 变更记录、CHANGELOG) | 随 1 |
| 3 | 升级守护进程 guardd | 5.2.0 |
| 4 | Agent 多主控回退 | 5.2.0 |
| 5 | E2E 测试接入 CI | 随 3/4 |
| 6 | 按钮可点性区分规范 | 5.2.x |
| 7 | 池塘增强(水庭模式 + 日夜涟漪) | 5.2.x |
| 8 | H5 移动端打磨 | 5.2.x |
| 9 | Agent 仓库版本线说明 | 随 3/4 |
| 10 | RePanel 旧仓库归档 | 用户 GitHub 侧 |

---

## 1. 状态页主题系统处置 + 死代码清理

### 1.1 现状

- `/status` 已取消(5.1),首页 = 内置探针页;
- 「状态页主题」安装/选择/删除功能(status_theme.go 的
  `/api/v1/status-theme/*` + 设置页状态页主题管理 + 内置主题 embed +
  `make status-theme` + `vite.status-theme.config.ts`)随之**失去展示入口**,成死功能;
- 该功能源自 FLYX 时代,允许上传第三方 HTML 主题包渲染状态页。

### 1.2 决策:删除整个状态页主题系统

理由:
1. 无展示入口 = 死功能;第三方主题无法获得「右上角登录小窗」等新能力;
2. 上传第三方 HTML 包 = 攻击面(任意外链 JS),保留无收益;
3. 符合 5.0「无兼容、干净基线」原则。
(替代方案:让选中主题渲染到首页——被否,理由同上;文档留档。)

### 1.3 删除清单

| 层 | 文件/位置 |
|---|---|
| 后端 | `internal/http/handler/status_theme.go`、`status_theme_test.go`;`internal/statustheme/`(theme.go、builtin/、theme_test.go);handler.go 中 `/api/v1/status-theme/*` 全部路由 + serveStatusTheme |
| 前端 | `pages/config/status-theme-manager.tsx`、`status-theme-settings.tsx`、`status-theme-config.ts`;config.tsx 中「状态页主题」分组与相关项;api/index.ts 的 statusTheme* 函数;i18n 文案 |
| 独立构建 | `vite.status-theme.config.ts`、`status-theme/index.html`、`status-theme/main.tsx`、package.json `build:status-theme`、后端 Makefile `status-theme` 目标 |
| CI/CD | ci-build.yml / release-panel.yml 中的 `make status-theme` 步骤 |
| 保留 | `src/status-theme/{status-page,ui,node-detail}.tsx`(首页与 /probe 在用)、公开状态 API(`/api/v1/public/status*`) |

### 1.4 验证

- `go build ./...` + 全量 `go test`;`npm run build`;
- 服务器:首页探针页、/probe/:id、登录小窗正常;设置页无「状态页主题」残留;
- 全仓 grep `status-theme|statustheme` 仅剩公开状态 API 与首页组件。

---

## 2. 文档归档与 CHANGELOG

- `docs/elyra-5.0-plan.md` 更新:标注已完成项(主题解耦/flyx 清理/品牌),guardd 移出;
- 新增 `docs/elyra-5.1.0-release-notes.md`:首页改探针页、登录小窗、验证码、游鱼层级、
  `.pc-mode #root` 纸色修复、SW 移除、主题切换修复;
- 补 `CHANGELOG.md`:4.0 → 5.1.0 各版本要点(从 dev-notes 与 tag 提取)。

---

## 3. 升级守护进程 guardd(5.2 核心)

### 3.1 目标

面板自升级全程**面板在线、进度连续**,无当前 2-3 秒黑屏与 502 窗口。

### 3.2 设计

| 项 | 方案 |
|---|---|
| 进程 | 新增 `elyra-guardd`(Go,同仓库 `cmd/guardd`),systemd 常驻;安装器统一管理 |
| 通信 | unix socket `/run/elyra-guard/guard.sock` + 状态文件 `/run/elyra-guard/status.json`(版本、阶段、百分比、错误) |
| 流程 | 面板下发任务 → guardd 下载/校验(sha256+sig)→ 解压到 staging → 原子切换 → 重启面板 → 回传结果;面板重启期间由 guardd 应答进度 API(面板侧由 helper 代理或前端直连 guardd 状态文件) |
| 回退 | 新二进制起不来(心跳超时)→ guardd 自动回滚旧版 + 标记失败 |
| 兼容 | 生产机路径钉在 `PANEL_DEPLOY_DIR=/opt/flyx-panel`、服务 `flyx-panel`;guardd 读同一 .env |
| 参考 | MMWX `mmwx-guardd-master`(已调研其 systemd 形态) |

### 3.3 前端

升级弹窗改为读 guardd 状态流(progress 轮询),移除 502 特判。

### 3.4 验证

测试机:升级 5.1.0→新版本全程 `curl /flow/test` 不断;kill -9 新进程 → 自动回滚。

---

## 4. Agent 多主控回退

### 4.1 目标

节点 Agent 不依赖单一面板地址:主控不可达时自动切备用地址/降级通道,面板显示连接状态徽标。

### 4.2 设计(参考 MMWX:master_url/recovery_url/backup_master_urls/connection_mode)

| 项 | 方案 |
|---|---|
| 配置 | config.json 增加 `backup_addrs []string`、`fallback_mode`(ws→http→pull) |
| Agent | 连接管理器:主地址失败重试 N 次后按序切备用;全部失败切 pull(agent 本地开小 API 等面板拉取) |
| 面板 | 记录节点 `last_conn_mode`、`fallback_since`、`push_fail_count`;节点列表显示「备用连接」徽标 + 悬停详情 |
| API | agent 上报字段与面板存储同步(新字段进 nodes 表) |

### 4.3 验证

测试机:停主面板 → agent 日志显示切换;节点列表出现备用徽标;主面板恢复 → 自动切回。

---

## 5. E2E 测试接入 CI

- Playwright:登录(含验证码关闭态)→ 建入站 → 建节点 → 建转发 → 订阅链接拉取 200 → 流量统计非零;
- 部署在 CI 的 bare-metal smoke 之后(起真实 paneld + 一台 mock agent 或单机节点);
- 关键用例失败即阻断 release。

---

## 6. 按钮可点性区分规范

- 统一四态:主按钮(solid 陶土橙)、次按钮(bordered)、危险(红)、禁用(灰+不可点);
- 落地:shadcn-bridge Button 的 variant 映射 + 设置页保存栏/弹窗按钮全量核对;
- 交付文档 `docs/ui-button-spec.md` + 全站截图走查。

---

## 7. 池塘增强

- **水庭模式**:设置页开关,固定"池塘面板"视图(鱼+涟漪全屏,无列表);
- **日夜涟漪**:随深浅模式切换涟漪配色/强度渐变动画(引擎已有 ripple 能力,补过渡);
- 参数化:鱼密度/大小/饵料颜色入设置(目前写死)。

---

## 8. H5 移动端打磨

- 底部导航热区 ≥44px、防误触;横屏布局复核;登录小窗移动端贴边适配(340px 上限改 min(92vw));
- 探针页 H5 断点复核(卡片 2 列 → 单列)。

---

## 9. Agent 仓库版本线

- agent-v5.0.0 与面板 5.2 的配套矩阵说明 + 节点批量升级指引写入 README/发布说明;
- 面板「节点升级」流程复核(agent 端 install.sh 已 Elyra 化)。

---

## 10. RePanel 归档(用户操作)

- GitHub 仓库 RePanel → Settings → Archive;本地不涉及。

---

## 风险与护栏

- 每项独立提交 + 测试;3/4 在测试机先行;
- 生产机(167.104.166.90)只部署已发布版本,不再手摆实验;
- 任何一项卡住超过一次迭代 → 汇报并降级优先级,不硬推。
