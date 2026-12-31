# 组件规范

## 文件结构
`<script setup lang="ts">` 在前，`<template>` 在后。组件专用布局写在末尾的 `<style scoped>`，公共样式放在 `src/style.css`。按需导入使用的 Element Plus 组件，首次使用的组件样式在 `main.ts` 引入。注释用简短中文说明意图。

## Props 与事件
- 用 `defineProps<{ ... }>()`、`defineEmits<{ name: [参数] }>()` 声明类型；对话框的打开状态用 `defineModel`（`v-model:open`）。
- 父组件需要的类型从组件导出，例如 `RowMenu.vue` 的 `MenuItem`、`BindDomainDialog.vue` 的 `BindPreset` / `BindResult`。

## 公共组件
| 组件 | 用途 |
| --- | --- |
| `WorkspaceShell` | 五种工作区布局、节点切换、手机菜单、页面搜索和快捷键 Ctrl / ⌘ K |
| `AppearancePanel` | 设置页和只读成员共用的布局、明暗选择 |
| `WorkbenchDock` | 多标签工作台底部的终端与日志 |
| `ThemeButton` | 在登录页和工作区顶栏切换深浅色 |
| `PageHeader` | 页面标题和说明，按钮放默认插槽 |
| `FilterField` | 通过 `v-model` 绑定搜索词，Esc 清空 |
| `MonitorSummary`、`HostInfo` | 展示主机用量、处理器与负载 |
| `MonitorHistory`、`MonitorTrend` | 查询历史采样，绘制支持触摸和键盘操作的趋势图 |
| `ListState` | 加载 / 错误（带重试）/ 空态，有数据时渲染默认插槽；`empty` 及空态文字可省略 |
| `RowMenu` | 行内“···”菜单，基于 `el-dropdown`；菜单项 `{ label, icon, danger?, divided?, onSelect }` |
| `CertPill` | 按 `certState()` 显示证书状态 |
| `OperationBanner` | 显示排队中 / 进行中 / 失败的长操作和日志入口，成功时不显示 |
| `BindDomainDialog` | 为项目、网站或面板绑定 / 编辑域名，完成后 emit `done({ operation, accessURL, domain })` |
| `AccessPanel`、`MCPPanel`、`UpgradePanel` | 面板设置中的访问设置、MCP 接入和版本升级 |

## 长操作
部署、启动 / 停止 / 重启 / 删除项目、申请证书都用 `useOperation(getter)`，把返回的 `operation`、`label` 交给 `OperationBanner`：

```ts
const { operation, label, busy, track } = useOperation(projects.operation)
if (await track(op, `部署 ${item.name}`, `${item.name} 部署完成`)) await load()
```

- `queued` 和 `running` 都算未完成，拿到最终结果后才提示成功（R23）。
- `track` 在读取失败或页面离开（取消）时返回 `null`，通常只在结果非空时重新加载列表。磁盘操作可能已经生效，读取结果失败时若仍在磁盘管理页，清除进行中提示并重新读取设备，不提示操作成功。
- 操作期间用 `busy` 禁用行操作。
- 例外：面板升级仍在 `UpgradePanel` 里每 3 秒轮询，因为升级期间请求失败表示面板正在重启，需要显示“重新连接”而不是报错。

## 列表与表单
- 需要跨行比较的列表用 `table.rtable`，单元格带 `data-label`，宽度不超过 980px 时按条目分组。编排项目可展开查看容器，静态网站使用卡片，实时进程保留横向滚动表格。常用操作直接显示，其余放进 `RowMenu`。
- 表单用 `el-form`、`label-position="top"` 和校验规则；文字字段的规则用 `trigger: ['blur', 'change']`，改正后错误立即消失。
- 对话框 `width="min(520px, calc(100vw - 32px))"`、`append-to-body`；抽屉 `size="min(720px, 100vw)"`、`class="app-drawer"`。
- 删除、解除绑定先用危险操作确认。容器项目删除使用含文件清理选项的对话框，默认焦点落在「取消」。只需文字确认时使用 `ElMessageBox.confirm`，确认按钮 `confirmButtonClass: 'el-button--danger'`。

## 样式
工作区占满视口。路由根节点使用 `.page`，标题下方的列表、图表、表单等组件自行滚动。长表格优先使用 `.list-panel` 和 `.tbl-wrap`，卡片集合使用 `.scroll-region`。检查窄屏、低高度窗口及工作台底栏展开后的可用空间。

颜色和尺寸取自 `style.css` 中 `:root` 的变量，`html.dark` 覆盖深色配色。`layout.css` 按 `html[data-layout]` 调整主题和间距。Element Plus 的变量映射到同一组值。调整页面时同时检查两种主题下的文字、操作按钮、弹窗与状态提示。图表使用相同的颜色变量，主题变化时重新绘制。

## 无障碍
只有图标的按钮要加 `aria-label`（和 `title`）。进行中的区域用 `role="status"`，错误用 `role="alert"`。菜单和对话框关闭后焦点回到触发按钮（Element Plus 默认如此）。

## 常见错误
- 关闭的 `el-dialog` 仍留在 DOM 中，测试脚本要选可见的那个（`offsetParent !== null`）。
- `OperationBanner` 已显示失败原因时，不要再弹错误提示。
