# PortForwardGo Secure/SecureX 替换 FLYX 三转发引擎 —— 可行性分析与方案

> 分析依据:
> - `~/pfgp_backend/reports/隧道协议综合规格.md`(Secure/SecureX 综合定稿)
> - `~/pfgp_backend/reports/secure_tunnel.md`(Secure = AES-128-GCM 逆向规格)
> - `~/pfgp_backend/reports/securex_tunnel.md`(SecureX = ChaCha20-Poly1305 逆向规格)
> - 本仓库 `go-gost/`(Agent 转发引擎)、`go-backend/internal/kernel/`(隧道/引擎编排)、`Tunnel` 模型
>
> 状态:分析定稿。用途:架构决策与二次开发设计,不含任何绕过授权的内容。

---

## 0. 一句话结论

**不能用一个协议"完整替换"三个引擎,但可以分层替换:** Secure/SecureX 只覆盖「单跳加密隧道 + 端口转发」这一层(即 GOST 引擎的 TLS/mTLS 隧道角色 + realm 的用户态转发角色);**nftables 必须保留**(内核计量/白名单/端口跳跃与隧道协议无关),GOST 的多跳链、WS/WSS、SNI 443 复用等能力不在该协议覆盖范围内,需保留 GOST 或另行实现。完整替换的正确姿势是「**协议层替换 + 能力层保留**」。

---

## 1. reports/ 协议完全理解(摘要)

三份报告逆向的是 **PortForwardGo(节点)v1.4.0** 的两种内置隧道协议:

| 维度 | Secure | SecureX |
|---|---|---|
| AEAD | AES-128-GCM,密钥 = `Secret[:16]` | ChaCha20-IETF-Poly1305,密钥 = `Secret[:32]`(必须 32B) |
| 密钥派生 | **零派生**(原样使用);MD5 只用于握手认证串 | 同左 |
| 传输 | TCP → 自研 framed-AEAD 流;UDP → KCP(kcp-go v5)+ 同一 AEAD 作 BlockCrypt | 同左(共用同一套帧/握手代码) |

### 1.1 帧格式(两协议共用)

```
[4B 混淆长度][12B 随机 nonce][密文(明文块 ≤4096B)][16B tag]
```

- 长度混淆:`out[i] = ctr[perm(i)] ^ len[i]`,`perm={2,0,3,1}`;两侧各维护 4B 方向计数器(初值 0,每帧 +1)
- nonce[0] 的 bit7 = 方向位:客户端→服务端=0,服务端→客户端=1(防反射)
- AAD = 该方向 4B 滚动计数器(隐式序列号,防重放/重排)

### 1.2 握手(承载在加密流之上,无挑战应答往返)

```
客户端                                         服务端
 1. probe: '0'|ts(LE 秒,±30min)|ruleID|nat=1|pad(150-250B,无 md5auth)
                                                 2. → [u16 LE len][客户端观测 IP 字符串]
 3. md5auth = md5hex(响应内容)
 4. formal: '0'|ts|ruleID|nat=2/3|pad(50-150B)|md5auth
                                                 5. → 校验 md5(本地 RemoteAddr 的 IP) → 隧道
```

- 类型字节:`0x30`='0'=TCP、`0x40`='@'=UDP
- nat 语义:1=探测;2=TCP 配对(connpool.Wait)/ UDP 正式会话;3=TCP 正式隧道(`handleMultiplexer` 多路复用中继)
- ruleID 为十进制字符串,服务端经 `xsync.Map` 查规则;错误串 `bad magic number / bad auth data / rule not found / wrong nonce direction`;无重试/降级

### 1.3 协议本质

**单跳、ruleID 定位、多连接多路复用、自研帧化 AEAD 加密的中继隧道协议**。Secure 与 SecureX 逐指令同构,唯一实质差异是底层 AEAD 原语。

---

## 2. FLYX 现有三引擎职责矩阵

| 引擎 | 数据面角色 | 承载协议 | 控制面 |
|---|---|---|---|
| **GOST(Agent 内置)** | 端口转发 + 加密隧道 + 多跳链 | TCP / UDP / TLS / WS / WSS / mTLS(GOST relay over 传输) | 面板经 WebSocket 下发 gost.json 热应用 |
| **realm** | 纯端口转发(明文) | TCP / UDP | 面板托管 realm 进程,转发 id 映射计数 |
| **nftables** | 内核级转发 + 计量 | TCP / UDP(内核栈) | 面板 SSH 下发规则;统计计数、白名单、Hysteria2 端口跳跃 |

另有两个与隧道协议**正交**的 Agent 能力:**TCP SNI 443 复用**(`x/handler/sni`,不解密分流)与**流量统计**(nftables 计数上报)。

---

## 3. 逐项能力比对

| 能力 | GOST | realm | nftables | Secure/SecureX | 结论 |
|---|---|---|---|---|---|
| 单跳加密隧道(TCP) | ✅ TLS/mTLS/WS/WSS | ❌ | ❌ | ✅ framed-AEAD | **可替换** |
| 单跳加密隧道(UDP) | ✅ GOST UDP relay | ❌ | ❌ | ✅ KCP+AEAD | 可替换(语义变化:UDP→KCP 有重传,见风险) |
| 明文 TCP/UDP 端口转发 | ✅ | ✅ | ✅ | ✅(加密承载) | 可替换,但 realm/nftables 的明文高吞吐特性丢失 |
| 多跳链路(前置→IX→落地) | ✅ GOST chain | ❌ | ❌ | ❌ 协议为单跳 | **不可原生替换**;需按段组合(每段一条 Secure 隧道)或扩展协议加 hop 字段 |
| WS/WSS 过 CDN | ✅ | ❌ | ❌ | ❌ 自研帧化,非 WebSocket | **不可替换** |
| SNI 443 端口复用 | ✅(与隧道协议正交) | — | — | — | **不受影响,保留** |
| 内核级转发数据面 | — | — | ✅ | — | **与协议无关,保留** |
| 流量计量/白名单/端口跳跃 | — | — | ✅ nftables | ❌ 纯用户态协议 | **不可替换,保留 nftables** |
| 规则多路复用 | ✅ | — | — | ✅ handleMultiplexer(ruleID) | 能力对齐良好 |
| 反重放/防反射 | 传输层特性各异 | ❌ | ❌ | ✅ 时间窗+计数器 AAD+方向位 | 强于现状 |

**结论:覆盖度 = 2/3 引擎的一部分。** 能替换:①GOST 的「单跳加密隧道」职责;②realm 的「用户态转发」职责。不能替换:nftables 全部职责 + GOST 的多跳/WS/WSS 职责。

---

## 4. 完整替换方法(分层方案)

### 4.1 目标架构

```
┌─────────────────────────────────────────────────────┐
│ 控制面:面板(隧道/线路/规则编排,WebSocket 下发)         │
├─────────────────────────────────────────────────────┤
│ 层1 隧道数据面:Secure/SecureX  ← 替换 GOST 单跳加密隧道 │
│ 层2 明文转发:  (可选)保留 realm,或统一走层1(加密)      │
│ 层3 内核能力:  nftables ← 保留(计量/白名单/端口跳跃)    │
│ 层4 高级隧道:  GOST 保留(多跳链、WS/WSS)或后续扩展      │
│ 正交能力:      SNI 443 复用 ← 保留(与协议无关)         │
└─────────────────────────────────────────────────────┘
```

### 4.2 三种实现路线对比

| 路线 | 做法 | 优点 | 缺点 | 结论 |
|---|---|---|---|---|
| **A. Agent 内置**(仿 go-gost connector 模式) | 在 `go-gost/x` 新增 `secure`/`securex` connector+handler,实现 framed-AEAD 流与握手;面板 `Tunnel.Protocol` 增加枚举 | 与现有引擎同进程,面板编排/统计/多节点同步全部复用;可共享 nftables 计量 | 需新增 ~千行级协议实现(帧/握手/KCP 集成) | **推荐** |
| B. sidecar 引擎(仿 realm 集成) | 独立二进制由面板托管(复用 `internal/kernel/realm.go` 的托管/计数映射模式) | 隔离性好,可独立升级 | 多一套进程编排/日志/升级;无法复用 Agent 的连接池与隧道组合 | 备选 |
| C. 整体替换 GOST 引擎 | 用 PFG 协议替换 Agent 转发栈 | — | 丢失多跳/WS/WSS/SNI 复用/调优/内核管理,**功能大幅回退** | 不推荐 |

### 4.3 关键设计点(按路线 A)

1. **角色映射**:FLYX 中转线路的入口节点 = Secure 服务端(listen),出口节点 = Secure 客户端(dial);与 PFG 协议角色天然对齐。
2. **ruleID**:映射为 FLYX 隧道/线路 ID 的十进制字符串;服务端按 ID 查线路配置(`handleMultiplexer` 等价于 FLYX 的 relay 转发)。
3. **多跳**:不做协议扩展时,链上每段各建一条 Secure 隧道(前置→IX、IX→落地),面板把三段编排成链;与 GOST chain 的差异仅是"每条隧道的传输独立",转发语义一致。
4. **密钥管理**:节点 `Secret` 需固定 32B(SecureX 硬性要求;Secure 取前 16B),两协议共用同一 Secret 可并存;面板新增密钥生成/下发(节点创建时生成 32B 随机 Secret,或隧道级 Secret)。
5. **兼容与回退**:`Tunnel.Protocol` 增加 `secure`/`securex` 枚举,与现有 `tls/mtls/ws/wss/tcp/udp` 并存;新旧隧道可同时存在,灰度切换,不做数据迁移。
6. **统计/白名单不变**:数据面仍是用户态流量,继续由 nftables 计数(入口/出口节点),白名单与端口跳跃照旧。

### 4.4 实现步骤(Agent 侧)

1. **帧层**:实现 §1.1 framed-AEAD 流(写侧 Encode/读侧 Decode、方向位、perm{2,0,3,1}、计数器 AAD);单测 + 与报告 §8 互操作速查自测向量对齐。
2. **握手层**:probe→读 `[u16 len][IP]`(5s 超时)→md5hex→formal;服务端按 nat=1/2/3 分发;时间戳 ±30min 校验;错误串对齐(便于排障)。
3. **UDP/KCP**:复用 kcp-go v5(go-gost 已依赖),以 AEAD 作 BlockCrypt;握手包作为 KCP 流普通数据。
4. **面板/模型**:`Tunnel.Protocol` 枚举 + 前端隧道表单选项 + 密钥下发 + Agent 配置渲染(gost.json 或内部配置结构)。
5. **统计/监控**:转发规则双向同步沿用现有 WebSocket 协议,无改动。

### 4.5 必须先验证的开放问题(实施前置)

reports 中明确标注、需抓包/黑盒确认后才能动工:

1. md5auth 的精确字符串形态(IPv6 表示、是否含端口);
2. nat=2 在 TCP 服务端的配对行为(connpool.Wait 完整路径);
3. KCP 会话参数(窗口/MTU/重传来源);
4. 客户端 dial 的 mode(2/3)由规则配置哪个字段决定;
5. UDP/KCP 侧帧格式与 TCP 一致性的直接抓包验证(报告对 UDP 仅调用级还原)。

---

## 5. 风险与注意

| 风险 | 说明 | 缓解 |
|---|---|---|
| 协议指纹/隐蔽性 | 自研帧化无 TLS SNI 与证书协商,指纹与原 GOST TLS 隧道、以及伪装流量不同,更易被识别 | 保持双协议并存;用户按需选择 |
| UDP 语义变化 | UDP→KCP 引入重传/延迟折衷,实时游戏/QUIC 场景表现不同于原生 UDP 转发 | 保留 GOST UDP relay 选项,不强制迁移 |
| 性能 | 单帧 4096B + Go AEAD,与 GOST relay 同量级;但替换 realm 明文转发会变慢 | realm 继续保留为高吞吐明文选项 |
| 合规与来源 | reports 为逆向产物;实现须基于规格文档独立编写,避免复制二进制/受版权代码 | clean-room 流程留痕;文档仅用于互操作 |
| 兼容性回归 | 现有 tls 隧道用户不受影响(协议字段驱动),但面板升级需保证旧配置可读 | 枚举加项不删项;契约测试 |

---

## 6. 分阶段计划

| 阶段 | 内容 | 验收标准 |
|---|---|---|
| P0 验证 | 抓包/黑盒确认 §4.5 五项开放问题 | 出具互操作测试向量(帧/握手字节级) |
| P1 面板 | 协议枚举、Secret 32B 生成下发、隧道表单 | 新建 secure/securex 隧道可保存下发 |
| P2 帧层 | Agent framed-AEAD 流实现 | 向量测试 + 与 PFG 节点互通(收发帧) |
| P3 握手+TCP 隧道 | 单跳 TCP 端到端 | FLYX 面板建 secure 隧道跑通 TCP 转发 |
| P4 UDP/KCP | KCP+AEAD | UDP 转发与流量统计正常 |
| P5 灰度与替换评估 | 与 tls/mtls 隧道并行,数据面指标对比 | 决定 realm/GOST tls 隧道是否下线 |

---

## 7. 附:互操作速查(写兼容实现需要)

- 密钥:SecureX 必须 32B,直接 `chacha20poly1305.New(Secret)`;Secure `AES-GCM(Secret[:16])`。
- TCP:建连即 framed-AEAD 流;发 nat=1 探测(`'0'|ts|ruleID|1|pad150-250`)→ 读 `[u16 len][IP]` → 发 nat=3 正式包(带 `md5hex(IP)`)→ 双向数据帧。
- UDP:KCP(conv 按 kcp-go v5 默认)+ AEAD BlockCrypt,type 字节 `'@'`,其余同 TCP。
- 每帧:随机 12B nonce,bit7=方向位(客户端发 0/服务端发 1),AAD=4B 方向计数器;时间戳 unix 秒,容差 ±30min;明文块 ≤4096B。



---

## 8. 方案决策(2026-12-01,正式选型)

**约束**:只保留 Secure/SecureX 隧道协议;必须保留多跳链路(前置→IX→落地)。

**选定方案:逐跳建链 + Agent 内置实现(协议零改动)。**

- 多跳链的每一段 = 一条独立 Secure/SecureX 隧道;段的**上游侧跑服务端(listen)**,**下游侧跑客户端(dial)**;
- IX 节点同跑双角色:对上游段为客户端、对下游段为服务端,解密→转发→再加密(与现有 GOST 链在 IX 的终结行为一致,无安全回退);
- ruleID = 每跳 hop ID;密钥 = 每跳(或每节点对)32B Secret,面板生成下发;
- 否决理由:扩展 hop 字段会偏离逆向定稿的字节级规格、破坏互操作验证;隧道嵌套有双重加密与 KCP 嵌套问题。
- 配套:移除 realm;GOST 隧道协议(tls/mtls/ws/wss)下线;保留 SNI 443 复用与内核/调优管理;nftables 保留作计量/白名单/端口跳跃,明文直转模式(forwardMode=nftables)下线。

**实施序**:P0 抓包确认五项开放问题 → P1 面板(每跳协议枚举+Secret 下发)→ P2 帧层 → P3 单跳 TCP 端到端 → P4 多跳编排联调 → P5 UDP/KCP 与灰度。

---

*文档结束。修订:v1.1(2026-12-01,新增方案决策)*
