import { expect, test } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import { createAppRouter, pageTitle } from './router'
import { groups } from './navigation'
async function open(path: string) {
  const router = createAppRouter(createMemoryHistory())
  await router.push(path)
  return router.currentRoute.value
}
test('未知路径重定向到概览', async () => {
  expect((await open('/no-such-page')).path).toBe('/')
  expect((await open('/projects/x/y')).path).toBe('/')
})
test('专用登录入口保留浏览器路径', async () => {
  const router = createAppRouter(createMemoryHistory(), '/private/login')
  await router.push('/private/login?from=bookmark')
  expect(router.currentRoute.value.fullPath).toBe('/private/login?from=bookmark')
  expect(router.currentRoute.value.matched).toHaveLength(1)
})
test('旧监控书签打开合并后的概览', async () => {
  const route = await open('/server/monitor')
  expect(route.path).toBe('/')
  expect(pageTitle(route)).toBe('概览 · LPanel')
})
test('服务器管理默认打开文件管理', async () => {
  const route = await open('/server')
  expect(route.path).toBe('/server/files')
  expect(pageTitle(route)).toBe('文件管理 · LPanel')
})
test('防火墙可从独立地址打开', async () => {
  const route = await open('/server/firewall')
  expect(route.path).toBe('/server/firewall')
  expect(pageTitle(route)).toBe('防火墙 · LPanel')
})
test('已注册页面显示对应标题', async () => {
  const titles: Record<string, string> = {
    '/': '概览', '/nodes': '节点管理', '/projects': '编排项目', '/images': '镜像管理', '/programs': '程序管理', '/sites': '静态网站', '/domains': '域名与证书',
    '/domains/acme-accounts': 'ACME 账户管理', '/domains/dns-accounts': 'DNS 账户管理', '/settings': '面板设置',
    '/server/processes': '实时进程', '/server/disks': '磁盘管理',
    '/fleet': '全局总览', '/fleet/operations': '批量运维', '/backups': '备份与恢复',
    '/databases': '数据库', '/tasks': '计划任务', '/alerts': '监控告警',
    '/security': '安全中心', '/terminal': '终端', '/logs': '日志中心',
    '/server/services': '系统服务', '/server/traffic': '网络流量', '/statistics': '网站统计',
  }
  for (const [path, title] of Object.entries(titles)) {
    const route = await open(path)
    expect(route.path).toBe(path)
    expect(pageTitle(route)).toBe(`${title} · LPanel`)
  }
})

test('交换空间可从独立地址打开', async () => {
  const route = await open('/server/swap')
  expect(route.path).toBe('/server/swap')
  expect(pageTitle(route)).toBe('交换空间 · LPanel')
})

test('时区与时间同步可从独立地址打开', async () => {
  const route = await open('/server/time')
  expect(route.path).toBe('/server/time')
  expect(pageTitle(route)).toBe('时区与时间同步 · LPanel')
})

test('DNS 设置可从独立地址打开', async () => {
  const route = await open('/server/dns')
  expect(route.path).toBe('/server/dns')
  expect(pageTitle(route)).toBe('DNS 设置 · LPanel')
})

test('所有业务路由在五种布局共用的导航中各有一个入口', () => {
  const paths = createAppRouter(createMemoryHistory()).getRoutes().filter(r => r.meta.title).map(r => r.path)
  expect(groups.flatMap(g => g.links.map(l => l.to)).sort()).toEqual(paths.sort())
})
