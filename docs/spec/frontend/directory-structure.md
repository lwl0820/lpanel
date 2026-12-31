# 目录结构

## 概述
前端在 `web/`（Vue 3 + TypeScript + Element Plus，Vite 构建）。页面用 vue-router history 模式，每个页面是 `src/views/` 下按需加载的文件。多个页面共用的界面放 `src/components/`，不含 Vue 状态的逻辑放 `src/` 下的 `.ts` 模块，旁边配 vitest 测试。

## 目录
```
web/src/
├── main.ts              按需导入 Element Plus 样式，初始化主题、路由和应用
├── App.vue              会话、登录、验证码、中文语言包、路由视图和页面标题
├── router.ts            路由与页面标题，配有 router.test.ts
├── navigation.ts         侧栏分组、页面和搜索关键词
├── layout.css             工作区和页面的自适应排版
├── style.css            深浅配色、Element Plus 变量映射、公共布局与控件样式
├── theme.ts             读取浏览器外观偏好并切换主题
├── api.ts               request()、auth、Operation 类型
├── *-api.ts             按后端模块封装：projects-api、sites-api、domain-api、upgrade-api
├── operation.ts         waitOperation() 轮询（纯函数，有测试）
├── useOperation.ts      页面内长操作状态，基于 waitOperation
├── useNodeList.ts       工作区与各页面共用的节点清单和刷新方法
├── useMonitorPoll.ts    主机用量、磁盘和进程的实时轮询
├── cert.ts              证书状态、剩余天数、概览待处理事项（纯函数，有测试）
├── format.ts            时间 / 日期 / 错误文字（纯函数，有测试）
├── icons.ts             AppIcon 使用的 SVG 路径
├── components/          登录、工作区导航、监控图表、资源操作、设置面板等组件
└── views/               各路由页面，包括概览、应用与数据、网站与域名、主机配置和面板设置
```

## 模块组织
- 新增页面时，在 `views/XxxView.vue` 写页面，在 `router.ts` 加路由和 `meta.title`。主导航入口放入 `navigation.ts` 的 `groups`，仅需搜索访问的子页面放入 `pages`。
- 页面专用的对话框和抽屉留在该页面。多个页面共用的界面，或有独立职责的界面区域，可移到 `components/`。
- 共用的计算、格式化和轮询等纯逻辑放在 `.ts` 模块。Vitest 在 Node.js 环境运行，纯逻辑模块应可独立测试。按实际回归风险补充 `*.test.ts`。
- 界面调整集中在页面和组件。接口变化时同步更新对应的 `*-api.ts` 与调用方。

## 命名
- 页面 `XxxView.vue`；公共组件用 PascalCase 名词（`RowMenu.vue`）；组合函数 `useXxx.ts`。
- 移动文件用 `git mv`，保留历史。
