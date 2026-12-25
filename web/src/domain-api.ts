import { request, type Operation } from './api'
import { currentHost } from './nodes-api'
export interface Binding { id: string; kind: 'panel'|'project'|'site'|'program'; resource_id: string; domain: string; upstream: string; http2?: boolean; directory: string; spa: boolean; service: string; container_port: number; host_port?: number; auto_certificate: boolean; certificate_status: string; certificate_error: string; expires_at: string; certificate_account_id?: string }
export type HTTP2Mode = 'per_domain' | 'shared' | 'unavailable'
export interface Access { panel_port: number; panel_domain: string; https: boolean; login_path: string }
export interface BindingResult { binding: Binding; operation: Operation|null; access_url: string }
export const isWildcardHostname = (hostname: string) => hostname.startsWith('*.')
export function panelLoginURL(access: Access, host = access.panel_domain || currentHost(), https = access.https): string {
  if (!host) return ''
  const hostname = host.includes(':') && !host.startsWith('[') ? `[${host}]` : host
  return `${https ? 'https' : 'http'}://${hostname}:${access.panel_port}${access.login_path || '/'}`
}
export const domains = {
 list: () => request<Binding[]>('/bindings'),
 http2: () => request<{ mode: HTTP2Mode }>('/bindings/http2'),
 save: (binding: Partial<Binding> & { acme_account_id?: string }) => request<BindingResult>('/bindings', { method:'POST', body:JSON.stringify(binding) }),
 remove: (id:string) => request<{ok:boolean}>(`/bindings/${id}`, {method:'DELETE'}),
 certificate: (id:string, accountId:string) => request<Operation>(`/bindings/${id}/certificate`, { method:'POST', body:JSON.stringify({ acme_account_id: accountId }) }),
 access: () => request<Access>('/system/access'),
 setLoginPath: (loginPath: string) => request<Access>('/system/access/login-path', { method: 'PUT', body: JSON.stringify({ login_path: loginPath }) }),
 operation: (id:string) => request<Operation>(`/operations/${id}`),
}
