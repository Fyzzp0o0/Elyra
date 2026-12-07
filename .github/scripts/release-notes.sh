#!/usr/bin/env bash
# Prints the GitHub Release notes for a version: its section of
# CHANGELOG.md (or, when it has none, the commits since the previous
# release), the release assets and the install commands.
#
# Usage: release-notes.sh VERSION REPO ASSET_PREFIX [SHA]
#   REPO          owner/name, e.g. Fyzzp0o0/Elyra
#   ASSET_PREFIX  release download base, e.g. https://github.com/Fyzzp0o0/Elyra
#   SHA           the commit being released (default HEAD)
set -euo pipefail

VERSION="$1"
REPO="$2"
ASSET_PREFIX="$3"
SHA="${4:-HEAD}"
CHANGELOG="${CHANGELOG:-CHANGELOG.md}"

# The version's section: from "## VERSION" up to the next "## " heading,
# without the heading and the date line under it. Accepts both
# "## 5.8.0" and "## 5.8.0(2026-12-07)" heading styles.
changes=""
if [ -f "$CHANGELOG" ]; then
  changes=$(awk -v v="$VERSION" '
    /^## / {
      if (found) exit
      heading = $2
      sub(/\([0-9]{4}-[0-9]{2}-[0-9]{2}\).*$/, "", heading)
      if (heading == v) { found = 1 }
      next
    }
    found && !started && /^[0-9]{4}-[0-9]{2}-[0-9]{2}$/ { next }
    found && /[^[:space:]]/ { started = 1 }
    found && started { print }
  ' "$CHANGELOG")
  # Changelog links are relative to the repo root; point them at GitHub.
  changes=$(printf '%s\n' "$changes" | sed -E \
    -e "s#\]\(\./([^)#]+)\.md#](https://github.com/$REPO/blob/main/\1.md#g")
fi

prev=$(git describe --tags --abbrev=0 --exclude "$VERSION" "$SHA" 2>/dev/null || true)

if [ -z "$(printf '%s' "$changes" | tr -d '[:space:]')" ]; then
  range="$SHA"
  [ -n "$prev" ] && range="$prev..$SHA"
  changes=$(git log --no-merges -n 50 --format='- %s' "$range")
  [ -n "$changes" ] || changes="- 没有新的提交"
fi

echo "## 更新内容"
echo
printf '%s\n' "$changes"
echo
if [ -n "$prev" ]; then
  echo "完整改动：[\`$prev...$VERSION\`](https://github.com/$REPO/compare/$prev...$VERSION) · [更新日志](https://github.com/$REPO/blob/main/CHANGELOG.md)"
  echo
fi

cat <<EOF
## 📦 发布资源（systemd 裸机部署）

- \`Elyra-Panel-linux-amd64\` / \`Elyra-Panel-linux-arm64\` —— 面板后端二进制
- \`Elyra-Guardd-linux-amd64\` / \`Elyra-Guardd-linux-arm64\` —— 升级守护二进制
- \`Elyra-Panel-frontend.tar.gz\` —— 面板前端静态资源
- 全部资产附带 \`.sha256\` 校验文件（面板与前端另附 \`.sha256.sig\` Ed25519 签名）
- \`panel_install.sh\` —— 面板安装 / 维护脚本（systemd + PostgreSQL/SQLite）

## 🚀 Quick Install

**面板（安装此版本 ${VERSION}）:**
\`\`\`bash
curl -L https://github.com/$REPO/releases/download/$VERSION/panel_install.sh -o panel_install.sh && chmod +x panel_install.sh && ./panel_install.sh
\`\`\`

**安装最新版:**
\`\`\`bash
curl -L https://github.com/$REPO/releases/latest/download/panel_install.sh -o panel_install.sh && chmod +x panel_install.sh && ./panel_install.sh
\`\`\`

**节点 Agent:**在面板「服务器管理 → 安装命令」生成专属命令执行（Agent 资产发布在 Elyra-agent 仓库的 agent-v\* Release）。
EOF
