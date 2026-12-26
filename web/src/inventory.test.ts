import { expect, test } from 'vitest'
import { linkedResource, resourcePath, serverURL, transferURL, withHubAlerts, type Resource } from './inventory'

test('从域名或容器进入所属项目时区分资源类型和服务器', () => {
  const project: Resource = { kind: 'project', id: 'app', name: '首页 & 活动', problem: false, state: '运行中' }
  const site: Resource = { ...project, kind: 'site' }
  const domain: Resource = { ...project, kind: 'domain', name: 'example.com', parent: 'project/app' }
  const container: Resource = { ...project, kind: 'container', name: 'web', parent: 'app' }
  expect(linkedResource([site, project], domain)).toBe(project)
  expect(linkedResource([site, project], container)).toBe(project)
  expect(linkedResource([site], domain)).toBeUndefined()
  const path = '/projects?q=' + encodeURIComponent(project.name)
  expect(serverURL('node-1', resourcePath(project))).toBe('/node/node-1' + path)
  expect(serverURL('', resourcePath(project))).toBe(path)
})

test('主面板告警归属实际节点，和从节点已报告的异常只计一次', () => {
  const cert: Resource = { kind: 'domain', id: 's1', name: 'demo.test', problem: false, state: '已启用' }
  const cpu: Resource = { kind: 'alert', id: 'cpu', name: 'CPU 使用率超限', problem: true, state: '异常' }
  const items = withHubAlerts([cpu, cert], [cpu, { ...cpu, id: 'cert/demo.test', name: '证书到期提醒' }, { ...cpu, id: 'memory' }])
  expect(items).toHaveLength(3)
  expect(items.every(item => item.problem)).toBe(true)
  expect(items[1].kind).toBe('domain')
  expect(items[2].hub).toBe(true)
  expect(cert.problem).toBe(false)
})

test('迁移具体数据库时保留连接和库名，连接本身不生成迁移入口', () => {
  const connection: Resource = { kind: 'database', id: 'DB-1', name: '生产', problem: true, state: '未连接' }
  const database: Resource = { ...connection, parent: connection.id, name: '测试+1&a' }
  expect(transferURL('node-1', connection)).toBe('')
  const target = new URL(transferURL('node-1', database), 'https://hub.example')
  expect(Object.fromEntries(target.searchParams)).toEqual({
    source: 'node-1', kind: 'database', resource: 'DB-1', database: database.name, action: 'transfer',
  })
  expect(resourcePath(database)).toBe('/databases?id=DB-1&database=' + encodeURIComponent(database.name))
})
