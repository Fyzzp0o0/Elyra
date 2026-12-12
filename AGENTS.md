# 提交流程规则(给 AI 与协作者)

## 提交前必跑(缺一不可)

```bash
./scripts/ci-check.sh
```

等价于 CI 的完整检查:后端 go vet + 全量测试、前端 eslint(CI 同款
error 规则)+ tsc + build。**全部通过才允许 push**。

## 发布前必查

1. push 后到 Actions 确认 main 的 ci-build 流水线是绿的;
2. 只有绿了才打 tag 触发发布;若 push 流水线红,先修再发布。

## 经验教训(2026-12)

- 本地只跑 build 不够:CI 的 eslint 有本地不生效的 error 级规则
  (如 jsx-a11y/no-static-element-interactions),曾导致 push 流水线
  批量红叉;
- 后端 e2e 会访问 GitHub API,CI 已注入 GITHUB_TOKEN;本地跑
  如遇限流是正常的。
