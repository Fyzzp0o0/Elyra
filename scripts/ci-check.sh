#!/usr/bin/env bash
# 提交前门禁:与 CI(ci-build.yml)完全一致的本地检查。
# 用法:./scripts/ci-check.sh(任一环失败即退出非零)
set -euo pipefail
cd "$(dirname "$0")/.."

echo "== 后端 go vet =="
(cd go-backend && go vet ./...)

echo "== 后端 go test =="
(cd go-backend && go test -count=1 ./...)

echo "== 前端 eslint(CI 同款) =="
(cd vite-frontend && pnpm exec eslint .)

echo "== 前端 tsc =="
(cd vite-frontend && npx tsc --noEmit)

echo "== 前端 build =="
(cd vite-frontend && pnpm run build)

echo "✅ ci-check 全部通过"
