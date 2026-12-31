# 页面状态

登录状态由 `App.vue` 持有。页面加载后根据 `auth.me()` 决定显示登录页还是路由内容。会话由后端 Cookie 维持，专用入口登录成功或退出登录后重新访问根路径。 [应用入口](../../../web/src/App.vue) · [请求入口](../../../web/src/api.ts)

[工作区导航](../../../web/src/components/WorkspaceShell.vue) 维护分类、菜单、工作台标签和搜索状态。[主题模块](../../../web/src/theme.ts) 在当前站点的 `localStorage` 中保存布局 `lpanel-layout`，默认分组侧栏。多标签工作台使用独立的 `lpanel-workbench-theme`，首次使用深色。其他布局共用 `lpanel-theme`，未选择时跟随系统。

工作台标签记录当前路由及参数。程序和目录切换通过路由参数恢复，终端页面在标签打开期间通过 `KeepAlive` 保留会话。切换服务器时整页加载，节点树只沿用工具路径。

列表、弹窗、表单和选中项由所属页面维护。用计算属性从实体推导界面状态，例如静态网站按 `kind` 和 `resource_id` 获取域名，概览从接口返回的证书数据计算待处理事项。 [静态网站](../../../web/src/views/SitesView.vue) · [概览](../../../web/src/views/OverviewView.vue)

列表加载、空态和报错通过 `ListState` 渲染。创建或编辑成功后重新读取服务端列表。证书任务提交后，静态网站先显示创建响应中的 HTTP 绑定，等操作结束再刷新 HTTPS 状态。失败原因由操作条或表单提示展示。 [列表状态](../../../web/src/components/ListState.vue) · [建站提交](../../../web/src/views/SitesView.vue)

面板升级需要跨服务重启恢复轮询。`UpgradePanel` 仅为这条流程用 `sessionStorage` 持久化操作信息。 [升级重连](../../../web/src/components/UpgradePanel.vue)
