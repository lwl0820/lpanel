import { apiURL, request } from './api'

export const engines = { mysql: 'MySQL', postgres: 'PostgreSQL', redis: 'Redis' }
export interface DatabaseServer {
  id: string; name: string; engine: keyof typeof engines; host: string; port: number; username: string; password?: string; tls: boolean; catalog: string
}
export interface DatabaseItem { name: string; size: number; owner: string }
export interface DBUser { name: string; host: string }
export interface Catalog { databases: DatabaseItem[]; users: DBUser[]; user_error: string }
const path = (id: string) => '/server/databases/' + id
const db = (name: string) => '?database=' + encodeURIComponent(name)
export const databases = {
  list: () => request<DatabaseServer[]>('/server/databases'),
  save: (s: DatabaseServer) => request<DatabaseServer>(s.id ? path(s.id) : '/server/databases', { method: s.id ? 'PUT' : 'POST', body: JSON.stringify(s) }),
  remove: (id: string) => request(path(id), { method: 'DELETE' }),
  catalog: (id: string, signal?: AbortSignal) => request<Catalog>(path(id) + '/catalog', { signal }),
  action: (id: string, body: object) => request<{ message: string }>(path(id) + '/actions', { method: 'POST', body: JSON.stringify(body) }),
  inspect: (id: string, name: string) => request<{ objects: number }>(path(id) + '/inspect' + db(name)),
  exportURL: (id: string, name: string) => apiURL(path(id) + '/export' + db(name)),
  importFile: (id: string, name: string, file: File, overwrite: boolean) => request(path(id) + '/import' + db(name) + '&overwrite=' + overwrite, {
    method: 'POST', body: file, headers: { 'Content-Type': 'application/octet-stream' },
  }),
}
