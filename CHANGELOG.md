# Changelog

## 5.10.1(2026-12-08)
- 修复「链路拓扑」探测链路保存异常:保存失败时前端不再用乐观列表覆盖
  (此前表现为链路出现几秒又消失),改为明确提示失败原因;后端持久化
  错误写入日志便于定位
- 升级:面板自升级即可(节点无需升级)

## 5.10.0(2026-12-08)
- 新增「链路拓扑」页(/topology):用户 → 入口 → 中转 → 落地 分层画布,
  节点健康色与延迟标注;拖拽拉线即可创建节点到任意目标的持续探测
  (仅 TCP / TCP+ICMP / 仅 ICMP 三模式,防禁 Ping),结果约 10 秒实时刷新
- 探测链路自适应基线告警:近 6 小时 P20 底噪 + IQR 动态基线,新链路
  5 分钟自学习,1000ms 硬熔断,支持手动告警阈值;详情抽屉提供 60 秒
  均值/失败率/丢包率与 30m/1h 延迟曲线
- 安全:拉取订阅 SSRF 防护补齐 IPv6 过渡编码(6to4/Teredo/NAT64)与
  ipv4-mapped 绕过
- 修复:「水庭模式」对未登录访客(含移动端)不生效;界面补充水庭
  模式与状态页的关系说明(两者正交,水庭优先)
- 升级:建议节点 Agent 升级至 agent-v5.10.0(拓扑探测任务通道需新版
  Agent;旧版 Agent 不影响既有功能)

## 5.9.1(2026-12-07)
- 修复「面板中转」GitHub 加速:镜像仓库白名单补上 Agent 仓库
  (Fyzzp0o0/Elyra-agent),国内节点经面板中转安装/升级 Agent 恢复可用
  (此前 install.sh / gost 二进制 / 校验文件会被镜像 404 拒绝)
- 升级:面板自升级即可(节点无需升级);使用「面板中转」加速的节点可重试安装/升级

## 5.9.0(2026-12-07)
- 生产部署前系统性代码清理(双仓):
  - 面板:删除后端 78 个死函数(含仅测试引用函数)与前端死文件/死 API/无用依赖;
    nftables 写入路径收尾(历史值自动归一化为 agent);
    发布脚本与工作流修复(Release Notes 正确摘取 CHANGELOG,guardd 校验签名补传);
    订阅流量数据接入自动保留策略(保留 400 天,每日自动清理历史聚合)
  - Agent(配套 agent-v5.8.0):Secure/SecureX 协议完整剥离;GOST 上游协议面裁剪,
    仅保留面板实际下发子集;安装名统一为 Elyra-Agent(修复「删除服务器」时节点自卸载被拒)
- 升级:建议节点 Agent 升级至 agent-v5.8.0;面板与既有 agent-v5.7.0 节点兼容,
  但安装名修复与协议裁剪仅在新版 Agent 生效

## 5.8.0(2026-12-07)
- Secure/SecureX 遗留完整剥离(见 archive/docs/secure-removal-plan.md):
  - 面板:协议常量/secure 元数据键/isSecureTunnelProtocol/
    legacy codec 分支/normalizeTunnelShell 残留/默认值兜底
    全部移除;密钥校验泛化(所有隧道必须有 Secret)
  - 「Secure 接入」(secure_access)功能整体剥离:前后端字段/
    UI/校验/下发分支删除,迁移 v12 删除 forward.secure_access 列
  - Agent 侧 dialer/listener/internal 三个 secure 包的剥离在本版未随发
    (在后续 agent 版本完成,并同步删除 secureclient 二进制与 e2e)

## 5.7.5(2026-12-07)
- 修复既有隧道更新报「不支持的隧道协议: secure」:写路径先把
  历史拼写(secure/securex/tls)精确映射为 elyrax 再严格校验,
  存量数据可正常编辑保存;真正未知的协议仍拒绝

## 5.7.4(2026-12-07)
- 修复新建隧道「unregistered dialer: tls」:前端表单三处硬编码
  旧协议 tls 全部改为 elyrax;后端写入路径仅接受 elyrax
  (secure/securex/tls 等历史拼写仅经 normalize 读取映射,
  迁移 v11 统一存量 chain_tunnel 协议)
- 修复转发链 service handler 对 elyrax 未注入 secret/route
  元数据(改用 tunnelCodecMetadata,覆盖 elyrax)

## 5.7.3(2026-12-07)
- 修复「服务管理」无法新建服务:节点表单仍校验已删除的 SSH
  字段(无输入框,校验静默失败)——全部剥离
- 修复 guardd 单元 HEALTH_URL 空端口导致的升级必败回滚
  (backend_port 变量名 + https)

## 5.7.2(2026-12-06)
- 剥离「面板后端地址」设置:节点安装/迁移命令的面板地址自动推导
  (panel_domain 优先 → 请求 Host,仅 HTTPS,默认 443);
  前端删除对应输入项,「面板域名」成为唯一公开地址配置
- 安装脚本:全新安装时读取不存在 .env 的 sed 噪音消除

## 5.7.1(2026-12-06)
- 安装流程对齐 PFG:装完不拉起服务,放好证书后手动
  systemctl enable --now;tls/cert.pem + tls/private.key 自动发现
  并默认 443
- 纯 HTTP 模式移除,面板仅 HTTPS;无证书启动报明确错误
- PostgreSQL 连接串改为 libpq 关键字格式(密码含 @ 原样直写,
  无需转义);pgloader 迁移自动编码
- 「关闭 HTTPS」菜单改为「生成自签证书」

## 5.7.0(2026-12-06)
- 全量品牌改名(默认不向下兼容,详见 archive/docs/rename-plan.md):
  - 显示名 Elyra Panel;二进制 Elyra-Panel/Elyra-Guardd 与
    Release 资产名;cmd 目录与升级链路全同步
  - 默认库 elyrapanel、SQLite 默认 Elyra-Panel.db、卸载从 .env
    推导库名(不再硬编码)
  - 面板↔Agent 协议头 X-Flyx-* → X-Elyra-*(与 agent-v5.7.0
    同窗口;旧 Agent 需重装)
  - RuntimeDirectory/启动日志/文档/CI 统一

## 5.6.1(2026-12-06)
- 原生 SSL(PFG 式):后端直挂证书监听 443,内置静态前端伺服,
  移除 nginx/Caddy 依赖(安装脚本同步清理,HTTPS 菜单改为
  写入 SERVER_CERT_FILE/SERVER_KEY_FILE + SERVER_ADDR=:443)

## 5.6.0(2026-12-06)
- 端口转发类型完整剥离:
  - 前端:类型下拉/转发引擎/类型筛选/分组/徽标/诊断分支删除,
    表单恒「隧道转发」
  - 后端:realm 引擎整套、engine 列、type==1 分支、分享端口
    能力(federation + PeerShareRuntime forward 角色)、
    nftables 模式(校验/流量采集/SSH 下发)全部删除
  - 迁移 v10:type=1 隧道级联清理、realm 内核行删除、
    forward_mode 归一化 agent
- Agent:realm 适配与 nftables 支持删除(agent-v5.6.0)

## 5.5.0(2026-12-06)
- ElyraX 完全体:
  - 隧道密钥轮换(手动按钮,新密钥全链下发零断流)
  - KCP FEC 自适应(2+1 冗余,丢包记忆驱动建连决策)
  - P4 轻档特征层:包长填充 + 恒速整形(表单开关,每跳生效)
  - P4 重档特征层:Reality 借壳(表单开关;节点 sing-box 注入
    Reality 入站/出站 + GOST 回环重绑)
  - 多路复用评估:relay 层已覆盖,不重复实现
- 修复:重建运行时 transport=adaptive 被降级为 tcp

## 5.4.0(2026-12-05)
- **ElyraX 协议完全替换 Secure/SecureX**:Noise IKpsk2 握手(X25519+
  前向保密)、ChaCha20-Poly1305 数据面、计数器防重放滑窗、
  1GiB/30min 重钥;握手/帧定长
- TCP/KCP 自适应:竞速建连(首成功即用)+ 运行中质量切换
  (丢包/RTT 迟滞防抖,会话无缝迁移)+ 双栈监听
- 隧道表单协议只读展示 ElyraX(无下拉);DB 迁移 secure/securex→elyrax
- 节点批量升级(agent-v5.2.0/v5.3.0):6 台全部就绪

## 5.3.0(2026-12-05)
- 表格视图 dnd-kit 平滑拖拽排序(节点/入站/隧道);列表样式剥离
- 批量操作新增置顶/上移/下移/置底(多选整块移动)
- MMWX 风格批量升级:逐台下发+间隔、失败即停(重试/跳过/停止)、
  状态徽章流、每台完整升级日志弹层
- 主控自动升级时段(设置→系统升级,默认 03:00-06:00,guardd 全程接管)
- 侧边栏改名:仪表盘/服务管理/节点管理/隧道管理,页面文案统一
- 修复:批量升级卡死(nodeListRef 快照/完成判定)、旧路径节点就地升级

## 5.2.1(2026-12-05)
- 入站/节点/隧道列表:剥离「列表」视图,保留卡片与表格
- 表格视图接入 dnd-kit 平滑拖拽排序(MMWX 风格动画,顺序持久化)
- 批量操作新增:置顶/上移/下移/置底(支持多选整块移动)
- 侧边栏改名:仪表盘/服务管理/节点管理/隧道管理,页面内部文案同步
- 服务管理页文案统一(服务器→服务)

## 5.2.0(2026-12-05)
- 升级守护进程 elyra-guardd:升级全程面板在线、原子切换、失败自动回滚;
  面板升级自动携带 guardd 自更新(无 guardd 环境回退旧流程)
- Agent 多主控回退:backup_addrs 备用地址自动切换、面板「备用连接」徽标、
  主控恢复自动切回
- E2E 链路接入 CI(登录→建节点→模拟 Agent→在线/备用断言)
- 按钮可点性规范文档;池塘增强(密度/鱼食色/水庭模式);
  探针页统计卡响应式;状态页主题系统移除

## 5.1.0(2026-12-05)
- 首页改为公开探针页(游鱼/纸色/节点详情),原 /status 永久重定向首页
- 全屏登录页移除,改为右上角小窗登录(与妙妙屋X 对齐,340px)
- 人机验证内联登录小窗,错误码提示(110200 域名不匹配)
- 全站陶纸统一:修复 `.pc-mode/.h5-mode #root` 纯白覆盖(线上实测)
- 游鱼层级:z-40 浮于模块之上、弹窗之下;侧边栏透明、顶栏纸色微模糊
- 移除 PWA/Service Worker(根除缓存劫持);主题切换修复(快照版本)
- 品牌资产 favicon/logo 使用 Elyra.jpeg

## 5.0.2(2026-12-04)
- 全站与探针页观感对齐(鱼浮层/陶纸/顶栏模糊/纸底首帧)
- 登录卡片透明与空白同色;主题切换按钮修复

## 5.0.1(2026-12-04)
- 鱼层浮于内容之上(z-40),列表不再遮鱼;--content1 恢复不透明陶纸

## 5.0.0(2026-12-04)
- flyx 标签全面清除(双仓零残留,无兼容原则):环境变量/storage 键/
  flyxApi/apiVersion/内核标识/nftables 表名/模板资产
- 主题系统解耦:深浅模式纯 dark class(elyra:theme),主题包删除
- 默认主题 = 游鱼 × 陶纸完全体;品牌资产 Elyra.jpeg
- 服务器部署路径钉住(PANEL_DEPLOY_DIR)

## 4.3.x(2026-12)
- 4.3.10 陶纸字体/背景色调/纸张颗粒;4.3.9 锦鲤池塘;4.3.8 恢复原版 UI
- 升级流程 502 加固、Github 代理默认关闭、状态页主题

## 4.2.x(2026-11)
- 节点归档/迁移、隧道质量检测、订阅重推、面板-Agent 握手加固

## 4.0-4.1(2026)
- 仓库拆分(Elyra / Elyra-agent)、品牌 Elyra 化起步
