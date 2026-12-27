import { createRouter, createWebHistory, type NavigationGuard, type RouteLocationNormalizedLoaded, type RouteRecordRaw, type RouterHistory } from 'vue-router'
import LoginCard from './components/LoginCard.vue'
import { nodeID } from './api'
// 从节点打开全局页面时回到主面板，保留来源、目标等参数。
const hubOnly: NavigationGuard = (to, from) => {
  if (!nodeID) return
  if (from.matched.length) window.location.assign(to.fullPath)
  else window.location.replace(to.fullPath)
  return false
}
export const routes: RouteRecordRaw[] = [
  { path: '/fleet', component: () => import('./views/FleetView.vue'), meta: { title: '全局总览' }, beforeEnter: hubOnly },
  { path: '/fleet/operations', component: () => import('./views/FleetOperationsView.vue'), meta: { title: '批量运维' }, beforeEnter: hubOnly },
  { path: '/backups', component: () => import('./views/BackupsView.vue'), meta: { title: '备份与恢复' } },
  { path: '/databases', component: () => import('./views/DatabasesView.vue'), meta: { title: '数据库' } },
  { path: '/tasks', component: () => import('./views/TasksView.vue'), meta: { title: '计划任务' } },
  { path: '/alerts', component: () => import('./views/AlertsView.vue'), meta: { title: '监控告警' } },
  { path: '/server/traffic', component: () => import('./views/TrafficView.vue'), meta: { title: '网络流量' } },
  { path: '/statistics', component: () => import('./views/StatisticsView.vue'), meta: { title: '网站统计' } },
  { path: '/security', component: () => import('./views/SecurityView.vue'), meta: { title: '安全中心' } },
  { path: '/terminal', component: () => import('./views/TerminalView.vue'), meta: { title: '终端' } },
  { path: '/logs', component: () => import('./views/LogsView.vue'), meta: { title: '日志中心' } },
  { path: '/server/services', component: () => import('./views/ServicesView.vue'), meta: { title: '系统服务' } },
  { path: '/', component: () => import('./views/OverviewView.vue'), meta: { title: '概览' } },
  { path: '/nodes', component: () => import('./views/NodesView.vue'), meta: { title: '节点管理' }, beforeEnter: hubOnly },
  { path: '/projects', component: () => import('./views/ProjectsView.vue'), meta: { title: '编排项目', section: 'containers' } },
  { path: '/images', component: () => import('./views/ImagesView.vue'), meta: { title: '镜像管理', section: 'containers' } },
  { path: '/programs', component: () => import('./views/ProgramsView.vue'), meta: { title: '程序管理' } },
  { path: '/sites', component: () => import('./views/SitesView.vue'), meta: { title: '静态网站' } },
  { path: '/domains', component: () => import('./views/DomainsView.vue'), meta: { title: '域名与证书' } },
  { path: '/domains/dns-accounts', component: () => import('./views/DNSAccountsView.vue'), meta: { title: 'DNS 账户管理' } },
  { path: '/domains/acme-accounts', component: () => import('./views/AcmeAccountsView.vue'), meta: { title: 'ACME 账户管理' } },
  { path: '/server', redirect: '/server/files' },
  { path: '/server/monitor', redirect: '/' },
  { path: '/server/processes', component: () => import('./views/ServerProcessesView.vue'), meta: { title: '实时进程' } },
  { path: '/server/files', component: () => import('./views/ServerFilesView.vue'), meta: { title: '文件管理' } },
  { path: '/server/disks', component: () => import('./views/ServerDisksView.vue'), meta: { title: '磁盘管理' } },
  { path: '/server/firewall', component: () => import('./views/ServerFirewallView.vue'), meta: { title: '防火墙' } },
  { path: '/server/swap', component: () => import('./views/ServerSwapView.vue'), meta: { title: '交换空间' } },
  { path: '/server/time', component: () => import('./views/ServerTimeView.vue'), meta: { title: '时区与时间同步' } },
  { path: '/server/dns', component: () => import('./views/ServerDNSView.vue'), meta: { title: 'DNS 设置' } },
  { path: '/settings', component: () => import('./views/SettingsView.vue'), meta: { title: '面板设置' } },
  { path: '/:pathMatch(.*)*', redirect: '/' },
]
export const routeLabel = (route: RouteLocationNormalizedLoaded) => String(route.meta.title ?? '概览')
// document.title 由 App 按登录状态设置：未登录为 LOGIN_TITLE，登录后为 pageTitle(当前路由)
export const pageTitle = (route: RouteLocationNormalizedLoaded) => `${routeLabel(route)} · LPanel`
export const LOGIN_TITLE = '登录 · LPanel'
export const createAppRouter = (history?: RouterHistory, loginPath = '') => createRouter({
  history: history ?? createWebHistory(nodeID && !loginPath ? `/node/${nodeID}/` : '/'),
  routes: loginPath ? [{ path: loginPath, component: LoginCard, strict: true, sensitive: true }] : routes,
})
