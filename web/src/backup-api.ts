import { apiURL, request, type Operation } from './api'
import { nodeRequest } from './nodes-api'
import type { DatabaseServer } from './database-api'

export const sourceKinds = {
  site: '静态网站', project: '编排项目', database: '数据库', volume: 'Docker 数据卷',
  program: '托管程序', file: '文件或目录', panel: '面板业务配置', backup: '已有备份',
}
export interface ArchiveSource { kind: keyof typeof sourceKinds; resource: string; database: string; pause: boolean }
export interface BackupPlan extends ArchiveSource { id: string; name: string; source: string; storage: string; keep: number }
export const storageKinds = { s3: 'S3 兼容存储', webdav: 'WebDAV', node: '其他节点' }
export interface BackupStorage {
  id: string; name: string; kind: keyof typeof storageKinds; endpoint: string; region: string
  bucket: string; prefix: string; user: string; secret?: string; node: string
}
export interface BackupRecord {
  id: string; plan: string; name: string; kind: ArchiveSource['kind']; source: string; storage: string; created: number; size: number
  engine?: DatabaseServer['engine']; connection?: string; database?: string
}
interface Named { id: string; name: string }
export interface BackupOptions {
  sites: Named[]; projects: Named[]; programs: Named[]; volumes: string[]; volume_error?: string
  databases: DatabaseServer[]; archives: BackupRecord[]
}
interface BackupOverview { plans: BackupPlan[]; storage: BackupStorage[]; records: BackupRecord[]; recent: Operation[] }
const path = '/server/backups'
const save = (type: string, item: Named) => request(path + '/' + type + (item.id ? '/' + item.id : ''), {
  method: item.id ? 'PUT' : 'POST', body: JSON.stringify(item),
})
export const backups = {
  list: () => request<BackupOverview>(path),
  options: (server: string, signal: AbortSignal) => nodeRequest<BackupOptions>(server, path + '/options', { signal }),
  savePlan: (plan: BackupPlan) => save('plans', plan),
  saveStorage: (storage: BackupStorage) => save('storage', storage),
  remove: (type: 'archive' | 'plans' | 'storage', id: string) => request(path + '/' + type + '/' + id, { method: 'DELETE' }),
  run: (id: string) => request<Operation>(path + '/plans/' + id + '/run', { method: 'POST' }),
  downloadURL: (id: string) => apiURL(path + '/archive/' + id),
  upload: (file: File) => request(path + '/import', { method: 'POST', body: file, headers: { 'Content-Type': 'application/zip' } }),
}
