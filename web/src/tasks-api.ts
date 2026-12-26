import { request } from './api'

export const taskKinds = { script: '执行脚本', service: '重启服务', url: '访问网址', cleanup: '清理日志', backup: '执行备份' }
export const taskStatus = { running: '执行中', success: '已完成', failed: '失败' }
export interface TaskAction { kind: keyof typeof taskKinds; target: string; days: number }
export interface ScheduledTask extends TaskAction {
  id: string; name: string; schedule: string; enabled: number; next: number; status?: keyof typeof taskStatus; started: number
}
export interface TaskRun {
  id: string; kind: TaskAction['kind']; name: string; started: number; finished: number; status: keyof typeof taskStatus; log: string; error: string; manual: number
}

export const tasks = {
  list: () => request<{ tasks: ScheduledTask[]; zone: string; time: string }>('/server/tasks'),
  save: (value: ScheduledTask) => request('/server/tasks' + (value.id ? '/' + value.id : ''), {
    method: value.id ? 'PUT' : 'POST', body: JSON.stringify({ ...value, enabled: Boolean(value.enabled) }),
  }),
  run: (id: string) => request('/server/tasks/' + id + '/run', { method: 'POST' }),
  remove: (id: string) => request('/server/tasks/' + id, { method: 'DELETE' }),
  history: (id: string, signal: AbortSignal) => request<TaskRun[]>('/server/tasks/history?task=' + encodeURIComponent(id), { signal }),
}
