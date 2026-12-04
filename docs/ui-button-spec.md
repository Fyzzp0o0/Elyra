# Elyra 按钮可点性规范

## 四态标准

| 态 | 用法 | 外观 |
|---|---|---|
| **主按钮** | 每个区域唯一的主要动作(保存/确认/登录/立即升级) | `<Button color="primary">` = 陶土橙底白字 |
| **次按钮** | 次要动作(取消/放弃/返回) | `<Button variant="bordered">` 或 `<Button variant="flat">`(灰底) |
| **通用按钮** | 列表/工具栏动作 | `<Button>` 默认灰 solid,或 `variant="light"` 文字按钮 |
| **危险动作** | 删除/卸载/回滚等不可逆操作 | `color="danger"`(红底白字)或 `variant="light" color="danger"`(行内红字) |
| **禁用** | 条件不满足 | `isDisabled`/`disabled` → opacity-50 + 不可点 |

## 组件映射(shadcn-bridge Button)

| heroui 用法 | 渲染 |
|---|---|
| `<Button color="primary">` | 陶土橙主按钮 |
| `<Button>`(默认) | 灰底通用按钮 |
| `<Button variant="bordered">` | outline |
| `<Button variant="flat">` | 灰底次级 |
| `<Button variant="light">` | 无底文字 |
| `<Button color="danger">` | 红底危险 |
| `<Button variant="light" color="danger">` | 行内红字危险 |
| `<Button isDisabled>` | 灰态不可点 |

## 检查清单

- 每个弹窗/表单有且只有一个 `color="primary"` 主按钮;
- 危险操作一律 danger 色,并与主按钮空间分离;
- disabled 必须同时不可点。
