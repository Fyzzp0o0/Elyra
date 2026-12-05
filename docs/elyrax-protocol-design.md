# ElyraX 隧道协议设计方案

> 2026-12-05。目标:**用单一新协议 ElyraX 完全替换 Secure/SecureX**,取
> WireGuard 之"芯"(握手/前向保密/防重放)+ 保留我们之"壳"(TCP 传输、
> 链式多跳、无固定握手指纹)。**不考虑 PFG 兼容**,只服务本项目链式代理。

## 0. 设计原则

1. 只拼装成熟件:Noise 握手(标准框架)、ChaCha20-Poly1305(x/crypto)、
   WG 式计数器与滑窗——不手搓新密码学;
2. 一个协议、一个密码算法(ChaCha20-Poly1305),不保留双协议分支;
3. 线格式版本化 + 文档化,独立于旧 Secure/SecureX;
4. 链路两端成对升级;旧协议在面板升级时一次性迁移。

## 1. 与现状/WireGuard 的定位

| 能力 | Secure/SecureX(现状) | WireGuard | ElyraX(目标) |
|---|---|---|---|
| 数据面 | AES-GCM / ChaCha20-Poly1305 | ChaCha20-Poly1305 | **ChaCha20-Poly1305** |
| 握手 | 双连接 + md5(IP) | Noise IK(X25519) | **Noise IKpsk2(X25519+PSK)** |
| 前向保密 | ❌ | ✅ | ✅ |
| 防重放 | ❌(随机 nonce) | ✅ TAI64N 滑窗 | ✅ 计数器 + 滑窗 |
| 重钥 | ❌ | ✅ | ✅(时间/流量触发) |
| 传输 | TCP / UDP-KCP 可选 | 仅 UDP | **TCP 优先 + KCP 自适应** |
| 握手指纹 | 无固定指纹 ✅ | 固定 148B ❌ | 无固定指纹 ✅ |

## 2. 线格式(核心规格)

### 2.1 密钥材料

- 隧道 Secret:32 字节随机数,hex 存面板(沿用 `newTunnelSecret` 生成方式);
- PSK = `HKDF(secret, "elyrax-psk")` 32B;握手用。

### 2.2 握手(Noise IKpsk2,单连接)

```
发起方(入口节点) → 响应方(出口/中转节点):
  e, es, s, ss: 发起方临时公钥 + 静态公钥用 PSK 混合加密

响应方 → 发起方:
  e, ee, se: 响应方临时公钥 + 静态加密

完成后双方派生:发送/接收密钥对(ChaCha20-Poly1305)+ 初始计数器 0
```

- 抗中继绑定:握手首帧携带 **32B 随机会话令牌**,响应方记录并校验一次
  (替代旧 md5(观测IP) 的职责,单连接即可);
- 握手超时 10s,失败即断。

### 2.3 传输帧

```
[8B 小端计数器][密文 + 16B Poly1305 标签]
nonce = 0x00000000 || 8B 计数器(96 位,WG 同款派生)
```

- 接收端维护 **滑窗(1024)**,计数器回退/重复的帧直接丢弃(防重放);
- 无 CRC(AEAD 已保证完整性)、无每包随机 nonce(计数器零成本)。

### 2.4 重钥(不影响稳定性与效率)

- 机制:Noise `Rekey` = 双方**本地**从当前密钥派生下一对密钥,**无握手
  消息、无往返、不断流**——连接全程不中断,每次派生成本约一次 HKDF(微秒级),
  效率影响 ≈ 0;
- 触发条件(字节触发为主,确定性、无时钟依赖):
  - **每方向计数超过 1 GiB** 时,该方向下一帧自动用新密钥(双方由同一
    计数器推算同一边界,天然同步);
  - **空闲重钥**:距上一帧 > 30 分钟时,下一帧发送前先重钥(接收方按同一
    规则在"超时后的首帧"处重钥)——纯字节触发已可去掉墙钟时间触发,
    避免两端时钟不同步的边界错位;
- 周期参数的影响面:只影响"单把密钥的暴露窗口"(越短,密钥泄露时可解密
  的流量越少)与派生次数(成本可忽略);不影响连接稳定性。

### 2.5 传输层

- 默认 TCP(单连接流式);
- UDP-KCP 可选(带 FEC 可选开关);
- **P3 自适应**:建连时 TCP/KCP 并行竞速,取先通者;运行中按丢包率/抖动
  迟滞切换(连续 3 次采样越阈值才切)。

## 3. 与旧协议的差异速查

| 项 | 旧 | 新 |
|---|---|---|
| 协议名常量 | `secure` / `securex` | `elyrax` |
| 握手 | 探测+正式双连接 | 单连接 Noise IKpsk2 |
| 认证 | md5(观测 IP) hex | 会话令牌 + Noise 认证 |
| 数据面 | AES-GCM / ChaCha | 仅 ChaCha20-Poly1305 |
| nonce | 每包随机 12B | 计数器派生 12B |
| 完整性 | AEAD + CRC | AEAD(无 CRC) |
| 重放 | 无 | 滑窗 |
| 前向保密 | 无 | 有 |
| 重钥 | 无 | 有 |

## 4. 替换触点击穿清单

### 4.1 面板(Elyra)

| 位置 | 改动 |
|---|---|
| `internal/http/handler/tunnel_protocols.go` | 常量 `TunnelProtocolElyraX = "elyrax"`;supported 集合只留 elyrax;metadata 键 `elyrax.secret`/`elyrax.route`;validate/isSecureTunnelProtocol 语义改 |
| `internal/http/handler/tunnel_mutations.go` | 默认协议、类型2取协议、validateTunnelSecretForRuntime、validateForwardSecureAccess 全部改 elyrax 语义 |
| `vite-frontend/src/pages/tunnel/tunnel-form-modal.tsx` | **显示协议但无下拉可选**:只读展示「协议:ElyraX」,无任何选择控件 |
| `vite-frontend/src/pages/forward/forward-form-modal.tsx` | protocol 判断改 `elyrax` |
| 其他 `"secure"` 引用(搜索) | 全量核对 |
| **迁移** | 面板升级时执行一次:DB `tunnels.protocol` 与相关 JSON 字段 `secure/securex → elyrax` |

### 4.2 Agent(Elyra-agent)

| 位置 | 改动 |
|---|---|
| `go-gost/x/internal/secure/*` | 新包 `x/internal/elyrax`(handshake/aead/frame/kcp/stream),旧包删除 |
| `go-gost/x/dialer/secure`、`x/listener/secure` | 新 `dialer/elyrax`、`listener/elyrax`;`register.go` 注册替换 |
| `go-gost/e2e/secureclient` | `e2e/elyraxclient` + e2e server 工具 |
| 测试 | 线格式黄金文件、握手/重放/重钥单测、3 跳链式集成测试 |

### 4.3 发布与升级顺序

1. **agent-v5.2.0**:内置 elyrax(同时仍能读旧配置里的 secure/securex
   一个过渡版本,便于节点分批升级);
2. **面板 5.4.0**:协议名/表单切换 + DB 迁移 + 只下发 elyrax;
3. 节点升级策略:面板"批量升级"分批完成;隧道两端版本不一致时该隧道
   暂不可用,面板提示。

## 5. 实施阶段

| 阶段 | 内容 | 验证 |
|---|---|---|
| P1 | ElyraX 协议核心(握手/帧/滑窗/重钥)+ 单测 + 黄金线格式 + 与现状的性能对比基准 | `go test` + bench:每包开销应低于现状(去随机 nonce/CRC) |
| P2 | 面板接线(常量/表单/迁移)+ 链式 3 跳 E2E + agent 过渡兼容 | E2E:入口→中转→出口通流量 |
| P3 | TCP/KCP 自适应(竞速建连 + 迟滞切换) | 弱网模拟:丢包 5% 自动切 KCP 且不抖动 |
| P4(可选) | 特征弱化:轻档(填充+恒速整形,按跳开关)/ 重档(Reality 壳,复用 Xray 成熟件) | 跨境跳试点 |

## 6. 风险与护栏

- 两端版本不同步 → 隧道断:面板强制同版升级提示 + agent 过渡版兼容旧配置;
- 新协议无第三方互操作:不影响(本就不需要);
- 性能回退风险:P1 结束时跑对比基准,慢于现状则回查(预期更快);
- 每阶段独立提交 + 全量测试,不混发。

## 7. 已拍板

1. ✅ 隧道表单**显示协议(ElyraX)但无下拉可选**,默认且唯一;
2. ✅ 重钥改为**字节触发(1 GiB/方向)+ 30 分钟空闲重钥**,见 §2.4;
3. ✅ 传输选项:自适应(默认)/仅 TCP/仅 KCP,作用于链路每一段(监听器双栈);
4. ✅ 黄金向量(官方 cacophony IKpsk2)+ 3 跳链式 E2E 已落地;
5. ✅ **完全体路线(2026-12-06 拍板,按序实施)**:

| 序 | 项 | 范围 | 备注 |
|---|---|---|---|
| E1 | **密钥轮换** | 面板:隧道「轮换密钥」按钮 + 全局自动轮换周期;生成新 Secret → 全链节点下发 → 新连接新握手(旧连接跑完,零断流) | Agent 无需改动(静态密钥由 Secret 派生,自动随轮换更新) |
| E2 | **KCP FEC 自适应** | ✅ 完成(kcp-go 内置 FEC 2+1,质量记忆自适应;BlockCrypt 共存实测通过) |
| E3 | **P4 特征层(轻档)** | 按跳开关:包长随机填充 + 恒速整形,抹平高熵长流特征 | 默认关 |
| E4 | ~~P4 特征层(重档 Reality 壳)~~ | **已废弃删除(2026-12-06 用户决策)**:仅 sing-box 内核可用 + 每包 ~29B TLS 记录头负重,不值 → 全部代码剥离 | 不做 |
| E5 | **多路复用评估** | ✅ **已覆盖**(2026-12-06 核实):relay handler/connector 经 mux.ServerSession(mux.version)在单条隧道连接上复用全部逻辑流——链式代理场景无需 ElyraX 级 mux,不重复造轮子 |

- 全部完成后进入**端口转发剥离**(方案文档已备)。

### E1 密钥轮换(✅ 已完成:后端 + 前端 + 部署)

### E2 FEC 自适应(细化设计)

- **不用 kcp-go 内置 FEC**(其块加密缓冲契约禁止包长扩展,冲突);改为
  **ElyraX 帧层 XOR 奇偶纠错**,对 KCP 与 TCP 都适用(实际只在 KCP 链路
  因高丢包启用):
  - 数据帧信封扩展为 `[1B 类型][4B 数据序号][载荷]`,类型新增 `0x03`
    = 奇偶帧,载荷 = `[8B 序号A][8B 序号B][A⊕B]`;
  - 发送端 fec 开启时:每帧保留上一帧,写当前帧 + 写(上一帧⊕当前帧)
    奇偶帧 → 冗余 50%;
  - 接收端:数据帧序号跳变(丢包)→ 等下一个奇偶帧用已收帧异或恢复;
  - **与防重放兼容**:奇偶帧携带自己的 AEAD 计数器(独立帧),不触发
    重放窗口误判;数据序号仅用于丢包恢复排序;
- **自适应开关**(PairConn 监控器):active = KCP 且连续丢包 ≥ 3 → 开;
  连续 3 个周期零丢包 → 关。TCP 链路恒关(TCP 自身可靠);
- 带宽代价 50% 仅在高丢包窗口内发生;恢复后自动关。

### E4 Reality 壳(细化设计)

- **目标**:隧道每一跳的 TCP 流量 = 包在 sing-box 的 **VLESS+Reality**
  借壳 TLS 1.3 内("看起来是访问真实网站"),ElyraX 帧照常承载其中;
- **架构(每跳)**:
  - **响应侧**:面板渲染 sing-box 入站(`vless+reality`,监听跳端口,
    借用域名/证书 + x25519 密钥 + shortId)→ 转发到本机 `127.0.0.1`
    上的 ElyraX 监听器(gost 服务改绑回环随机端口);
  - **拨号侧**:链 hop 的 dialer 改为 sing-box `vless+reality` 出站
    (目标 = 下一跳 `节点:端口`,serverName/公钥/shortId 一致);
  - ElyraX 握手/帧/自适应全部不变,只是外面多一层壳;
- **密钥材料**:面板每隧道生成 x25519 密钥对 + shortId + 从配置的
  真实站点列表选 serverName,随运行时下发给链路各节点;
- **降级**:shell 开启的隧道若某节点 sing-box 内核缺失/异常 →
  该跳回退裸 ElyraX(面板诊断提示),不阻断链路;
- **开关**:隧道级字段 `shell`(off/reality),UI 与「流量整形」并列;
- **实施拆分**:E4a 面板 shell 字段全链路(✅ 已完成)→
  E4b sing-box 入站+出站渲染 → E4c 密钥材料与回退 → E4d E2E。

### E4b 渲染落点(细化)

- **集成点**:节点 sing-box 配置 = `internal/kernel/render.go` 的
  `renderSingbox`(节点内核渲染,subscription 入站同一管线);
- **响应侧(每跳监听节点)**:在节点 sing-box 配置中追加
  Reality 入站:
  ```json
  {"type":"vless","tag":"tunnel-<id>-in","listen":"0.0.0.0",
   "listen_port":<跳端口>,
   "users":[{"uuid":"<生成>","flow":"xtls-rprx-vision"}],
   "tls":{"enabled":true,"server_name":"<借壳域名>",
     "reality":{"enabled":true,"handshake":{"server":"<借壳域名>",
     "port":443},"private_key":"<x25519>","short_id":["<shortId>"]}},
   "inbounds"... → 该入站直连 handler = 转发 127.0.0.1:<回环 ElyraX 端口>}
  ```
  GOST 的 ElyraX 监听器(原跳端口)改绑回环随机端口;
- **拨号侧(每跳上游节点)**:GOST 链 dialer 的 addr 改指
  `127.0.0.1:<本地 sing-box 回环入站>`,该回环入站路由到
  Reality 出站(server_name/public_key/short_id 与响应侧一致)→
  下一跳 `节点:跳端口`;
- **密钥材料**:每隧道一份 x25519 私钥 + shortId + 借壳域名
  (面板配置的真实站点池),随 runtime 下发;渲染 = 纯模板注入,
  sing-box 版本 >= 1.8 即可。
