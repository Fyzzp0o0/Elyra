# Elyra 4.2.0 设计文档:节点归档与换机迁移(借鉴 MMWX,适配自身架构)

> 状态:已实现并发布 4.2.0(2026-12-04)。

> 实施简化:S6 原计划给 Agent 注册协议增加 `-n` 参数;实现时确认现有
> bootstrap→节点绑定(GetNodeBootstrapToken)与同 node_id 会话抢占已满足
> 迁移需求,故 **Agent 无需发版**,迁移命令直接复用安装命令模板。
> 目标能力:与妙妙屋X 对齐——**换机器节点配置不丢失,只改 IP 即可**;删除的节点可恢复。

---

## 1. 背景与目标

研读妙妙屋X(miaomiaowuX / mmwx-agent)后确认其核心机制:所有逻辑配置在主控数据库,
agent 是无状态执行体;换机器 = 复用同一身份重装 → 主控全量重推配置 → 业务不变。

**我们(Elyra)已经是同构架构**(面板持配置、agent 执行),缺口只在三处:
1. 节点删除是物理级联删除,误删/换机场景无归档可恢复;
2. 没有「换机迁移」的引导流程(复用身份、自动重推、更新 IP);
3. 没有面向运维的「重推配置」入口(底层能力其实已存在,见 §2)。

本版本补齐这三块,**不改动 Secure/SecureX 协议与多内核外挂架构**。

---

## 2. 现有代码基础(已核实)

| 能力 | 位置 | 复用方式 |
|---|---|---|
| 节点身份 | `model.Node.Secret` + `BootstrapToken`(一次性引导,首连换长期 Secret) | 迁移命令复用 bootstrap 机制 |
| 隧道跳引用 | `chain_tunnel`(tunnel_id/node_id/port/strategy/inx/protocol/connect_ip) | 归档快照按 node_id 收集 |
| 级联删除 | `Repository.DeleteNodeCascade`(forward_ports/chain_tunnel/federation 绑定/kernels/node_traffic/node) | 归档后再执行级联;恢复=写回+重推 |
| **重连自动恢复** | `Handler.onNodeOnline` → `reconcileNodeKernels` + `reconcileSharedNodeRuntime` + `redeployLocalNodeRuntime`(+ 失败重试队列) | **迁移后 agent 首连即自动全量恢复**,基本不用新造 |
| 手动重推入口 | `/api/v1/tunnel/batch-redeploy`、`/api/v1/forward/batch-redeploy` | 「重推配置」按钮按 node_id 聚合调用 |
| 安装命令生成 | `nodeInstall`(bootstrap + 面板地址 + 下载地址) | 迁移命令 = nodeInstall 的变体 |

**关键结论:换机后配置自动恢复的引擎已经存在**(onNodeOnline 协调器),本版本主要工作是
「归档快照 + 迁移引导 + 重推入口 + 前端界面」。

---

## 3. 功能结构总览

```
4.2.0
├── A. 节点归档与回收站
│     A1. 删除节点 → 自动生成可恢复快照(默认归档,可选彻底删除)
│     A2. 节点回收站页面(列表/详情/恢复/彻底删除/清理)
│     A3. 恢复节点 → 写回引用 + 触发重推
├── B. 换机迁移向导
│     B1. 节点操作菜单「换机迁移」
│     B2. 生成迁移安装命令(复用节点身份,含新机器提示)
│     B3. 新机器执行 → agent 首连 → 面板识别迁移态 → 自动全量恢复
│     B4. 向导内更新节点 IP/地址(订阅、分享链接自动跟随)
│     B5. 迁移完成确认(新机器系统信息/在线状态/恢复结果摘要)
└── C. 节点「重推配置」(运维入口)
      C1. 节点操作菜单「重推配置」:聚合该节点参与的全部隧道+转发+内核重推
      C2. 重推结果报告(成功/失败/离线的项目清单)
```

---

## 4. 详细设计

### 4.1 A. 节点归档与回收站

#### 数据模型(新表 `node_archive`)

```sql
CREATE TABLE node_archive (
  id           BIGSERIAL PRIMARY KEY,
  node_id      BIGINT NOT NULL,            -- 原节点 id(恢复时用于写回)
  name         TEXT NOT NULL,              -- 节点名(归档时可编辑?)
  snapshot     JSONB NOT NULL,             -- 完整快照(见下)
  deleted_at   TIMESTAMP NOT NULL DEFAULT now(),
  reason       TEXT NOT NULL DEFAULT ''    -- 归档原因(删除/迁移)
);

-- snapshot 结构(JSONB):
{
  "node": { ...全节点行(secret 加密存储,仅恢复时用)... },
  "chain_tunnels": [ ...该 node_id 的所有隧道跳行... ],
  "forward_ports": [ ...该 node_id 的所有转发端口行... ],
  "federation_bindings": [ ... ],
  "kernels": [ ... ],
  "tunnel_names": { 隧道id: 名称 }        -- 用于恢复后重推与 UI 展示
}
```

> 说明:`secret` 是节点身份,归档时必须保留(加密写入,恢复时原样写回);
> 节点流量历史 `node_traffic` 不归档(保留在库中不被级联即可,见 A1 事务细节)。

#### A1. 删除流程(改造 `DeleteNodeCascade`)

```
nodeDelete(id, {uninstall, purge})
  1. purge=false(默认):
     a. 在事务中:收集快照 → 写入 node_archive → 执行现有级联删除
        (node_traffic 改为保留:迁移到归档行引用或继续存在,见边界 4.4-①)
     b. uninstall=true 时:先走现有 agent 卸载流程(不改)
  2. purge=true(回收站里的「彻底删除」):
     a. 直接执行现有级联删除 + 删除对应 node_archive 行
```

#### A2. 回收站接口与页面

| 接口 | 方法/路径 | 说明 |
|---|---|---|
| 列表 | `POST /api/v1/node/archive/list` | 分页,返回 id/node_id/name/deleted_at/快照摘要(隧道数/转发数) |
| 详情 | `POST /api/v1/node/archive/detail` | 完整快照(secret 脱敏展示) |
| 恢复 | `POST /api/v1/node/archive/restore` | 见 A3 |
| 彻底删除 | `POST /api/v1/node/archive/purge` | 删归档行(数据已随 A1 级联删除) |

页面:`节点` 页顶部 tab 或独立「回收站」入口 → 归档列表 → 行内「恢复 / 彻底删除」。

#### A3. 恢复流程

```
restore(archiveID)
  1. 校验:原 node_id 未被占用(若已有同名/同 ID 节点 → 返回冲突提示,由用户改名)
  2. 事务:从快照写回 Node 行(原 id 若空闲则复用,否则分配新 id 并重写快照内所有 node_id)
         + 写回 chain_tunnel / forward_ports / federation_bindings / kernels
  3. 触发 §4.3 的「按节点全量重推」(节点在线即推,离线进入重试)
  4. 返回恢复结果(节点 id + 重推摘要)
```

---

### 4.2 B. 换机迁移向导

#### B1/B2. 生成迁移安装命令

接口:`POST /api/v1/node/migrate/command`  body: `{id}`
返回:`{installCommand, nodeID, name, 提示:命令在新机器以 root 执行}`

生成逻辑:
```
1. 校验节点存在且 is_remote=0(远程/联邦节点不适用迁移,见边界 4.4-②)
2. 生成新 bootstrap token 写入该节点行(SetNodeBootstrapToken,复用现机制)
3. 复用 nodeInstall 的命令模板:下载 install.sh + -a 面板地址 -t <新bootstrap> -n <nodeID>
   (命令带 -n 节点 id:agent 首连时用 bootstrap 注册到指定 node_id)
4. 节点置 migrate_pending 状态(迁移中,列表显示「迁移中」徽标)
```

> Agent 侧改动:install.sh/agent 注册协议新增可选的 `-n <node_id>` 参数
> (bootstrap 注册时面板本就用 bootstrap→node 绑定;本次显式传 node_id 以
> 保证「旧机器尚未下线、新机器同时连上」时正确抢占同一节点身份)。

#### B3. 新机器首连 → 自动恢复

```
新 agent 首连(bootstrap + node_id)
  → ws 服务器:bootstrap 注册绑定到 node_id
     · 若旧机器仍在线:踢掉旧 session(同一 node_id 只保留最新连接)
     · 清空 bootstrap,换取长期 secret
  → 触发现有 onNodeOnline(nodeID) 协调器:
     reconcileNodeKernels → reconcileSharedNodeRuntime → redeployLocalNodeRuntime
     (该节点作为入口/中转/出口涉及的全部隧道 + 转发 + 内核自动重推)
  → migrate_pending 清除 → 面板记录迁移事件(时间/旧 IP/新 IP)
```

#### B4. 更新 IP(向导内一步完成)

```
迁移向导步骤 2:「更新节点地址」
  - 展示当前 server_ip,输入新 IP(或留空=自动用 agent 上报的 IP)
  - 保存 = 现有 nodeUpdate 的地址字段
  - 订阅/分享链接无需额外操作(生成时读节点 server_ip,自动跟随)
  - 涉及该节点的隧道若配了 connect_ip(自定义连接 IP),向导列出提醒用户核对
```

#### B5. 完成确认

向导步骤 3:轮询节点状态(复用现有节点状态接口)直到:
- 在线 + 恢复结果摘要(内核/共享监听/本地转发各项 ✓/✗)→ 显示「迁移完成」;
- 超时(默认 120s)仍离线 → 显示「节点未上线,恢复任务已挂起,上线后自动执行」。

#### 前端结构

```
节点操作菜单(每行/详情):
  + 「换机迁移」→ 打开迁移向导 Modal(3 步:命令 → 改 IP → 确认)
  + 「重推配置」→ 确认框 → 结果报告 Modal
节点列表:迁移中的节点显示「迁移中」徽标(migrate_pending)
```

---

### 4.3 C. 节点「重推配置」(独立运维入口)

接口:`POST /api/v1/node/redeploy`  body: `{id}`
逻辑:
```
1. 收集该 node_id 参与的隧道(chain_tunnel 全表扫描 node_id 命中)→
   逐个调用隧道配置构建器并推送(复用 batch-redeploy 的单隧道路径)
2. 转发:该节点的本地转发端口(redeployLocalNodeRuntime 已有)
3. 内核:reconcileNodeKernels(已有)
4. 汇总返回:{隧道重推 n 条 ✓/✗、转发 ✓/✗、内核 ✓/✗、离线项列表}
```
> 与迁移向导共用同一后端函数(`redeployNode(nodeID)`)——迁移只是多一步身份抢占。

---

### 4.4 边界与异常

1. **删除时 node_traffic 的去留**:流量历史是计费依据。A1 级联保留 node_traffic,
   归档快照记录其 node_id;恢复时若节点 id 复用则历史自然续上,否则通过
   `node_id` 更新迁移历史归属。
2. **远程/联邦节点**:`is_remote=1` 的节点禁止迁移向导(地址由对方面板管理);
   但允许归档/恢复(恢复后仍需对方重新连接)。
3. **旧机器仍在线时迁移**:B3 的「同 node_id 最新连接抢占」保证配置只推给新机器;
   旧 session 被踢后其 agent 自动重连 → 因 bootstrap 已清空且 secret 已轮换,
   旧机器重连会注册失败并退避(与现有节点重装行为一致)。
4. **迁移中断**(命令生成了但新机器没执行):migrate_pending 保持,不影响旧机器
   正常业务(旧 session 仍在)。提供「取消迁移」清除 pending + 作废新 bootstrap。
5. **恢复冲突**:恢复时原 node_id 被新节点占用 → 返回明确错误 + 快照内 node_id
   重映射为新 id(端口范围冲突时提示用户先改端口)。
6. **批量删除**:现有批量删除入口默认走归档(与单删一致),回收站支持批量恢复。
7. **订阅/分享链接**:基于节点 server_ip 生成,换 IP 后自动正确;无缓存问题
   (现有实现按需生成)。

---

## 5. 迁移时序(文字版)

```
用户                      面板(主控)                         新机器 agent
 │  [节点操作→换机迁移]        │                                  │
 ├──────────────────────────►│ 生成 bootstrap+迁移命令,migrate_pending
 │◄──────────────────────────┤ 显示安装命令
 │  复制命令到新机器执行       │                                  │
 │──────────────────────────────────────────────────────────────►│ 执行 install.sh -n 5 -t <bs>
 │                            │◄─────WS 首连(bootstrap,node 5)────│
 │                            │ 校验 bootstrap→绑定 node 5
 │                            │ 踢旧 session(如有),换长期 secret
 │                            │ 触发 onNodeOnline(5):
 │                            │   内核恢复→共享监听→本地转发 全量重推
 │  [向导步骤2:改 IP]          │                                  │
 ├──────────────────────────►│ nodeUpdate(server_ip=新IP)
 │  [向导步骤3:确认]           │                                  │
 ├──────────────────────────►│ 轮询状态→在线+恢复摘要✓→完成
 │◄──────────────────────────┤ 迁移完成(订阅/分享自动用新IP)
```

---

## 6. 测试计划

### 后端(go-backend)
- `TestNodeArchiveSnapshotAndRestore`:删除(归档)含隧道/转发的节点 → 快照完整 →
  恢复 → 引用行数一致 → 触发重推调用;
- `TestNodeArchivePurge`:彻底删除无归档残留;
- `TestMigrateCommandAndBootstrap`:迁移命令含 bootstrap 与 node_id;取消迁移作废
  bootstrap;
- `TestMigrateReconnectTakesOverSession`:同 node_id 新连接抢占、旧连接被踢;
- `TestRedeployNodeAggregates`:重推报告聚合(在线/离线混合);
- 契约测试:删除→归档→恢复全链路(PostgreSQL)。

### Agent(go-gost)
- 注册协议支持 `-n` 参数(bootstrap 绑定指定 node_id)的单测;
- 被踢后重连退避行为。

### 前端
- 回收站页 CRUD;迁移向导三步流;重推结果报告;迁移中徽标。

### 手工验收(真实机器,不碰生产)
1. 拿测试节点 A(含隧道+转发)删除 → 回收站可见 → 恢复 → 配置与流量历史完整;
2. 节点 B 迁移:命令在新机器执行 → 自动恢复 → 改 IP → 订阅链接指向新 IP →
   隧道连通;
3. 重推配置按钮:在线节点立即恢复,离线节点显示挂起。

---

## 7. 实施步骤(评审通过后执行)

| 步骤 | 内容 | 产出 |
|---|---|---|
| S1 | 后端:node_archive 模型+迁移/快照 repo 方法 | 表结构+CRUD |
| S2 | 后端:删除流程改造(默认归档)+回收站 4 接口 | API |
| S3 | 后端:迁移命令接口+迁移状态字段+取消迁移 | API |
| S4 | 后端:redeployNode 聚合重推+报告 | API |
| S5 | ws 服务器:同 node_id 会话抢占(迁移场景) | 协议 |
| S6 | Agent:install.sh/-n 注册参数+bootstrap 绑定 | Agent 2.1.0 |
| S7 | 前端:回收站页+迁移向导+重推报告+徽标 | UI |
| S8 | 测试:§6 全部 + CI 绿 | 测试报告 |
| S9 | 发版:面板 4.2.0 + Agent 2.1.0(Agent 线仅协议小增) | Release |

> 版本规则:面板 4.2.0(次版本,新功能);Agent 2.1.0(小功能)。
> 两仓库同时发版,按既有双线流程。

---

## 8. 验收标准

1. 删除任意节点后,回收站出现完整快照;恢复后隧道/转发/订阅配置与删除前一致;
2. 换机迁移全流程 ≤ 3 步(命令→改 IP→确认),新机器上线后配置自动恢复,
   用户无需重配任何隧道/转发;
3. 迁移或重推期间,旧机器业务不受影响(旧 session 被踢前新机器已接管);
4. 全部测试绿 + CI 绿 + 双仓库签名 release。
