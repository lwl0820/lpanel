# 页面状态

登录状态由 `App.vue` 持有。页面加载后根据 `auth.me()` 决定显示登录页还是路由内容。会话由后端 Cookie 维持，专用入口登录成功或退出登录后重新访问根路径。 [应用入口](../../../web/src/App.vue) · [请求入口](../../../web/src/api.ts)

[工作区导航](../../../web/src/components/WorkspaceShell.vue) 维护分组展开、侧栏收起、菜单和搜索状态。[主题模块](../../../web/src/theme.ts) 只在当前站点的 `localStorage` 中保存明暗偏好 `lpanel-theme`，未选择时跟随系统。

工作区通过 [useNodeList](../../../web/src/useNodeList.ts) 向子页面提供同一份节点清单和刷新方法。侧栏、切换菜单与全局总览只计入已接入的在线和离线节点。没有从节点时直接展示工具分组，有从节点时在当前服务器下展示工具分组。切换服务器时整页加载，只保留工具路径，从跨节点页面进入服务器时打开概览。

列表、弹窗、表单和选中项由所属页面维护。用计算属性从实体推导界面状态，例如静态网站按 `kind` 和 `resource_id` 获取域名，概览从接口返回的证书数据计算待处理事项。 [静态网站](../../../web/src/views/SitesView.vue) · [概览](../../../web/src/views/OverviewView.vue)

列表加载、空态和报错通过 `ListState` 渲染。创建或编辑成功后重新读取服务端列表。证书任务提交后，静态网站先显示创建响应中的 HTTP 绑定，等操作结束再刷新 HTTPS 状态。失败原因由操作条或表单提示展示。 [列表状态](../../../web/src/components/ListState.vue) · [建站提交](../../../web/src/views/SitesView.vue)

面板升级需要跨服务重启恢复轮询。`UpgradePanel` 仅为这条流程用 `sessionStorage` 持久化操作信息。 [升级重连](../../../web/src/components/UpgradePanel.vue)
