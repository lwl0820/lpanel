import { request, type Operation } from './api'
import { currentHost } from './nodes-api'
export interface BindingDNS { status: 'created' | 'existing' | 'unmatched' | 'failed'; message: string; address?: string }
export interface Binding { id: string; kind: 'panel'|'project'|'site'|'program'; resource_id: string; domain: string; upstream: string; http2?: boolean; directory: string; spa: boolean; service: string; container_port: number; host_port?: number; dns?: BindingDNS; auto_certificate: boolean; certificate_status: string; certificate_error: string; expires_at: string; certificate_account_id?: string }
export type HTTP2Mode = 'per_domain' | 'shared' | 'unavailable'
export interface Access { panel_port: number; panel_domain: string; https: boolean; login_path: string; public_ip?: string }
export interface BindingResult { binding: Binding; operation: Operation|null; access_url: string }
export const isWildcardHostname = (hostname: string) => hostname.startsWith('*.')
export const isIPAddress = (host: string) => host.includes(':') || /^\d+(?:\.\d+){3}$/.test(host)
export function bindingMessages(op: Operation, name: string): [string, string | ((done: Operation) => string)] {
  if (op.kind === 'dns' || op.kind === 'dns_certificate') {
    const action = op.kind === 'dns' ? '检查并添加 DNS 解析' : '处理 DNS 解析并配置 HTTPS'
    return [`为 ${name} ${action}`, done => done.log.length <= 120
      ? done.log.replaceAll('\n', ' · ')
      : `${name} 已处理完成，请在域名与证书中查看各域名的结果`]
  }
  return [`为 ${name} 配置 HTTPS`, `${name} 证书已启用`]
}
export function panelLoginURL(access: Access, host = access.panel_domain || currentHost(), https = access.https): string {
  if (!host) return ''
  const hostname = host.includes(':') && !host.startsWith('[') ? `[${host}]` : host
  return `${https ? 'https' : 'http'}://${hostname}:${access.panel_port}${access.login_path || '/'}`
}
export const domains = {
 list: () => request<Binding[]>('/bindings'),
 http2: () => request<{ mode: HTTP2Mode }>('/bindings/http2'),
 save: (binding: Partial<Binding> & { acme_account_id?: string; skip_dns?: boolean }) => request<BindingResult>('/bindings', { method:'POST', body:JSON.stringify(binding) }),
 resolve: (id: string) => request<Operation>(`/bindings/${id}/dns`, { method: 'POST' }),
 remove: (id:string) => request<{ok:boolean}>(`/bindings/${id}`, {method:'DELETE'}),
 certificate: (id:string, accountId:string) => request<Operation>(`/bindings/${id}/certificate`, { method:'POST', body:JSON.stringify({ acme_account_id: accountId }) }),
 access: () => request<Access>('/system/access'),
 detectPublicIP: () => request<{ public_ip: string }>('/system/access/public-ip/detect'),
 setPublicIP: (publicIP: string) => request<Access>('/system/access/public-ip', { method: 'PUT', body: JSON.stringify({ public_ip: publicIP }) }),
 setLoginPath: (loginPath: string) => request<Access>('/system/access/login-path', { method: 'PUT', body: JSON.stringify({ login_path: loginPath }) }),
 operation: (id:string) => request<Operation>(`/operations/${id}`),
}
