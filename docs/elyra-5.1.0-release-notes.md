# Elyra 5.1.0 发布说明

## 变更
1. 首页即探针页:`/` 展示公开状态页(游鱼/节点/历史);`/status*` 301 → `/`;
   节点详情公开路径 `/probe/:id`。
2. 登录:全屏页移除 → 右上角小窗(340px,与妙妙屋X 对齐),含验证码内联、
   Passkey/GitHub 登录、语言切换。
3. 验证码:Turnstile 内联小窗;错误码提示(110200 域名不匹配)。
4. 视觉:陶纸全站统一(含 `.pc-mode #root` 修复)、鱼层 z-40、侧栏透明、
   顶栏纸色微模糊、登录卡同色、SW 移除。

## 运维
- 生产机:n-ui.com 手动部署 5.1.0(官方资产+SHA256 校验),备份清理,
  .env 钉住 PANEL_DEPLOY_DIR=/opt/flyx-panel。
- 新 Turnstile 密钥(hostname n-ui.com)已配置并实测可渲染。
