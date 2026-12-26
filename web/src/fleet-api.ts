import { hubRequest } from './api'
import type { ArchiveSource } from './backup-api'
import type { TaskAction } from './tasks-api'

export const fleetActions = {
  transfer: '迁移与恢复', deploy: '部署应用', upload: '上传文件', config: '修改配置', task: '执行任务', upgrade: '分批升级',
}
export interface FleetRequest {
  action: keyof typeof fleetActions; targets: string[]; batch_size: number; source: string; item: ArchiveSource
  options: { path: string; database: string; deploy: boolean; overwrite: boolean }
  connections: Record<string, string>
  task: TaskAction; project: { name: string; compose: string; environment: string }; content: string
}
export interface FleetPreview {
  label: string
  targets: { id: string; name: string; batch: number; impact: string[]; conflicts: string[]; error: string }[]
}
export interface FleetStep {
  job: string; actor: string; action: FleetRequest['action']; label: string; node: string; name: string; batch: number
  status: 'queued' | 'running' | 'success' | 'failed'; progress: number; message: string
  log: string; error: string; created: number; updated: number
}
export const fleet = {
  preview: (input: FleetRequest) => hubRequest<FleetPreview>('/fleet/preview', { method: 'POST', body: JSON.stringify(input) }),
  run: (input: FleetRequest, file?: File) => {
    const details = JSON.stringify({ ...input, confirmed: true })
    let body: FormData | string = details
    if (file && input.action === 'upload') {
      body = new FormData()
      body.append('details', details)
      body.append('file', file)
    }
    return hubRequest<{ job: string }>('/fleet/run', { method: 'POST', body })
  },
  jobs: (signal: AbortSignal) => hubRequest<FleetStep[]>('/fleet/jobs', { signal }),
}
