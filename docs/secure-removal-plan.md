# Secure/SecureX 遗留清理清单(未动代码,仅盘点)

> 目标:把仓库里所有旧协议(Secure/SecureX)残留精确剥离,**不触碰其他功能、接口、API**。
> 本文只做清单;每个「决策项」需要确认后再实施。
> 依据:对两个仓库全量 grep + 逐文件核对(2026-12-07)。

---

## A. Agent 仓库(Fyzzp0o0/Elyra-agent)—— 已基本干净

| # | 位置 | 现状 | 动作 | 影响/风险 |
|---|---|---|---|---|
| A1 | `go-gost/x/dialer/secure/`、`x/listener/secure/`、`x/internal/secure/` | **空目录**(旧文件早已删除,git 未跟踪) | `rmdir` 三个空目录 | 无(不产生二进制变化,Agent **无需发版**) |
| A2 | `x/listener/elyrax/listener.go:2`、`x/dialer/elyrax/dialer.go:2` 注释"replaces the legacy Secure/SecureX listener/dialer" | 说明性注释 | 保留(历史说明,不影响功能) | 无 |
| A3 | `x/config/parsing/tls.go`、`x/internal/util/tls/tls.go` 中的 `"secure"`(TLS 协议名关键词列表、`InsecureSkipVerify`) | **TLS 配置**,与 Secure 协议无关 | 不动 | — |

**结论:Agent 无需任何实质剥离,不需要发版。**

---

## B. 面板仓库(Fyzzp0o0/Elyra)

### B1. `internal/http/handler/tunnel_protocols.go`(核心残留)

| # | 行 | 内容 | 动作 | 影响 |
|---|---|---|---|---|
| B1-1 | 15-16 | 常量 `TunnelProtocolSecure = "secure"` / `TunnelProtocolSecureX = "securex"` | 删除 | 需同步删除所有引用(见 B2/B3/B4) |
| B1-2 | 23-24 | `tunnelMetadataSecretKey = "secure.secret"` / `tunnelMetadataRuleIDKey = "secure.ruleId"` | 删除 | 仅 legacy codec 使用 |
| B1-3 | 33-35 | `legacyTunnelProtocols` map 引用上面两个常量 | **保留 map**(读旧库映射用),值改写字面量 `"secure"`/`"securex"` | 不影响存量数据兼容 |
| B1-4 | 69-73 | `isSecureTunnelProtocol()` | 删除 | 调用点:B4、B1-5 |
| B1-5 | 88-89 | `tunnelCodecMetadata` 的 `case TunnelProtocolSecure, SecureX → secure.secret/secure.ruleId` | 删除该分支(elyrax 分支保留) | 读旧备份时经 `normalizeTunnelProtocol` 先映射为 elyrax,不会再走到该分支 |
| B1-6 | 95-110 | `validateTunnelSecretForRuntime` 用 `isSecureTunnelProtocol` 判断"是否需要密钥" | **泛化**:去掉协议判断,统一要求 Secret 非空(elyrax 同样需要) | 功能保留(空密钥拦截),行为对所有隧道一致 |
| B1-7 | 143+ | `validateForwardSecureAccess`(Secure 接入校验) | **决策项 B4** | 见下 |

### B2. `internal/http/handler/tunnel_runtime.go`(默认值残留,5.7.4 漏改处)

| # | 行 | 内容 | 动作 |
|---|---|---|---|
| B2-1 | 313 | `protocol = TunnelProtocolSecure` | → `TunnelProtocolElyraX` |
| B2-2 | 384 | `defaultString(target.Protocol, TunnelProtocolSecure)` | → `TunnelProtocolElyraX` |
| B2-3 | 446 | `defaultString(chainNode.Protocol, TunnelProtocolSecure)` | → `TunnelProtocolElyraX` |

### B3. `internal/http/handler/tunnel_state.go`(默认值残留)

| # | 行 | 内容 | 动作 |
|---|---|---|---|
| B3-1 | 501 | `defaultString(..., TunnelProtocolSecure)` | → `TunnelProtocolElyraX` |
| B3-2 | 529 | 同上 | → `TunnelProtocolElyraX` |
| B3-3 | 559 | 同上 | → `TunnelProtocolElyraX` |

### B4. ⚠️ 决策项:「Secure 接入」(forward 的功能,不是协议残留)

现状:`forward.secure_access` 列 + 前后端字段都还在,**但该功能依赖 Secure 协议**:
- `forward_services.go:539`:`protocol=="tcp" && SecureAccess>0 && isSecureTunnelProtocol(tunnel.Protocol)` 才生效 → 对 elyrax 隧道 **永远不会触发** = 功能已死;
- 关联代码:`forward_mutations.go:70-72`、`kernel_protect.go:164`、`kernel_external.go:368`、`model.go:59-61/980`、`repository_control.go:64`、前端 `api/types.ts:67`、`pages/forward.tsx:393/1139/1163/1341/1356`。

**二选一(需你定):**
- **B4-a 保留功能、移植到 elyrax**:SecureAccess 从「Secure 协议接入」改为「ElyraX 协议接入」——改动 = 后端判定改 `isElyraXProtocol` + Agent 侧对应接入能力核对 + 前端文案。影响面较大、需 Agent 配合;
- **B4-b 剥离功能**:前后端字段/列/校验/UI 全部删除(与端口转发剥离同套路,含 DB 列清理)。改动 = 纯删除,风险小。

> 我的建议:**B4-b**——隧道本身已全程 elyrax 加密,"加密接入"这一层入口价值已被覆盖;且 B4-a 会重新引入"转发端口上的协议终结"复杂度,与当前简化方向相反。

### B5. 测试与文档

| # | 位置 | 动作 |
|---|---|---|
| B5-1 | `tunnel_protocols_test.go` 中 legacy 断言(isSecure/normalize/validate) | 同步 B1 后更新;`normalizeTunnelProtocol` 三映射断言**保留** |
| B5-2 | 各 test/contract 里的 `"secure"` 字面量 | 已在前几轮批量改为 `elyrax`;本轮再全量 grep 收尾 |
| B5-3 | `docs/elyrax-protocol-design.md` 第 85/105-114/119 行 | 标注「Secure/SecureX 已完全剥离」,历史迁移表格保留为记录 |
| B5-4 | `README.md` / CHANGELOG | 无 secure 表述残留(已核对,无需动) |

### B6. 保留不动(存量兼容,刻意保留)

| 项 | 原因 |
|---|---|
| `normalizeTunnelProtocol` + `legacyTunnelProtocols`("secure/securex/tls"→elyrax) | 读旧库/旧备份时精确映射,是兼容通道不是协议实现 |
| 迁移 v11(chain_tunnel 协议值清洗) | 已发布,历史数据依赖它 |
| DB `secure_access` 列 | 取决于 B4 决策(B4-b 才删) |

---

## C. 实施顺序与发布

1. B2/B3(默认值改 ElyraX,纯替换,零风险)
2. B1-1~B1-6(删常量/函数/legacy codec 分支 + 密钥校验泛化)
3. B4 按你的决策执行(a 或 b)
4. B5 测试/文档收尾 + 全量回归(后端 15 包 + 前端构建 + 安装器回归)
5. **发布**:面板发新版(建议 5.8.0,属"内部清理"非用户功能);
   Agent 仓库 = 只删三个空目录 = **不发版**;若 B4 选 a 则 Agent 同窗口发版。

## D. 风险清单

- B1-6 的密钥校验泛化:确认所有 elyrax 隧道创建路径都会写入 Secret(现状 = 创建时强制生成 ✓);
- B2/B3 默认值改动:确保不改变"空协议 = elyrax"以外的行为(默认值本就是兜底,正常数据已带 elyrax);
- 联邦/备份导入路径 = 经 `normalizeTunnelProtocol` 映射后 = 不受 B1 删除影响(已核对调用链)。
