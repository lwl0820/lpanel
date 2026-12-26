import { ref } from 'vue'
export interface User { username: string; role: 'admin' | 'viewer' }
export const readOnly = ref(false)
export const canVisit = (path: string) => !readOnly.value || ['/', '/fleet', '/security', '/server/traffic', '/statistics'].includes(path)
export interface LoginCaptcha { required: boolean; image?: string }
export interface Operation { id: string; kind: string; status: 'queued' | 'running' | 'success' | 'failed'; log: string; error: string; created_at: string; updated_at: string }
export class APIError extends Error {
  constructor(public status: number, public code: string, message: string) { super(message) }
}
async function requestEndpoint<T>(endpoint: string, options: RequestInit = {}): Promise<T> {
  const headers = options.body instanceof FormData ? options.headers : { 'Content-Type': 'application/json', ...options.headers }
  const response = await fetch(endpoint, { ...options, credentials: 'same-origin', headers }).catch(() => {
    throw new APIError(0, 'network_error', '无法连接服务器，请检查网络后重试')
  })
  const body = await response.json().catch(() => {
    throw new APIError(response.status, 'invalid_response', `服务器返回异常（HTTP ${response.status}），请稍后重试`)
  })
  if (!response.ok) throw new APIError(response.status, body.error?.code ?? 'request_failed', body.error?.message ?? '请求失败，请重试')
  return body as T
}
// 每个标签页由地址决定目标，切换服务器时整页打开，避免沿用上一台机器的表单和轮询。
export const nodeID = typeof window === 'undefined' ? '' : window.location.pathname.match(/^\/node\/([A-Za-z0-9_-]+)(?:\/|$)/)?.[1] ?? ''
export function apiURL(path: string) {
  return nodeID ? `/api/v1/nodes/${nodeID}/proxy${path}` : `/api/v1${path}`
}
export function request<T>(path: string, options?: RequestInit): Promise<T> {
  return requestEndpoint<T>(apiURL(path), options)
}
export function hubRequest<T>(path: string, options?: RequestInit): Promise<T> {
  return requestEndpoint<T>(`/api/v1${path}`, options)
}
export const auth = {
  me: () => hubRequest<User>('/auth/me'),
  login: (username: string, password: string, loginPath?: string, captcha?: string, code?: string) => requestEndpoint<User>(loginPath || '/api/v1/auth/login', { method: 'POST', body: JSON.stringify({ username, password, captcha, code }) }),
  captcha: (loginPath: string, refresh = false) => {
    const endpoint = loginPath ? `${loginPath}?captcha=1` : '/api/v1/auth/captcha'
    const refreshQuery = refresh ? (loginPath ? '&refresh=1' : '?refresh=1') : ''
    return requestEndpoint<LoginCaptcha>(endpoint + refreshQuery, { cache: 'no-store' })
  },
  logout: () => hubRequest<{ ok: boolean }>('/auth/logout', { method: 'POST' }),
}
