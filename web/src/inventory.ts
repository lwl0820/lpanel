export const resourceKinds = {
  site: '网站', domain: '域名与证书', project: '编排项目', container: '容器', program: '托管程序',
  database: '数据库', service: '异常服务', alert: '监控告警', node: '服务器',
}
export interface Resource {
  kind: keyof typeof resourceKinds; id: string; name: string; domains?: string[]; state: string
  parent?: string; problem: boolean; detail?: string; expires_at?: string; hub?: boolean
}
export interface Inventory { items: Resource[]; today: number | null; warnings: string[]; remote_alerts?: Record<string, Resource[]> }

export function withHubAlerts(resources: Resource[], alerts: Resource[] = []) {
  if (!alerts.length) return resources
  const items = [...resources]
  for (const alert of alerts) {
    const index = items.findIndex(item =>
      (item.kind === 'alert' && item.id === alert.id)
      || (item.kind === 'program' && 'program/' + item.name === alert.id)
      || (item.kind === 'domain' && 'cert/' + item.name === alert.id))
    if (index === -1) items.push({ ...alert, hub: true })
    else if (!items[index].problem) items[index] = { ...items[index], problem: true, detail: alert.name }
  }
  return items
}
export function serverURL(id: string, path = '/') {
  return id ? '/node/' + encodeURIComponent(id) + path : path
}
export function resourcePath(item: Resource) {
  const name = encodeURIComponent(item.name)
  const id = encodeURIComponent(item.id)
  switch (item.kind) {
    case 'site': return '/sites?q=' + name
    case 'project': return '/projects?q=' + name
    case 'program': return '/programs?id=' + id
    case 'domain': return '/domains?q=' + name
    case 'database': return '/databases?id=' + id + (item.parent ? '&database=' + name : '')
    case 'container': return '/logs?source=container&target=' + id
    case 'service': return '/server/services?q=' + name
    case 'alert': return '/alerts'
    case 'node': return '/nodes'
  }
}
export function transferURL(id: string, item: Resource) {
  if (item.kind === 'database' && !item.parent) return ''
  if (!['site','project','program','database'].includes(item.kind)) return ''
  const params = new URLSearchParams({ action: 'transfer', source: id, kind: item.kind, resource: item.id })
  if (item.kind === 'database') params.set('database', item.name)
  return '/fleet/operations?' + params
}
export function linkedResource(items: Resource[], item: Resource) {
  if (item.kind === 'domain') return items.find(s => s.kind + '/' + s.id === item.parent)
  if (item.kind === 'container') return items.find(s => s.kind === 'project' && s.id === item.parent)
}
