import { request, type Operation } from './api'

export type ToolFeature = 'disks' | 'swap' | 'firewall' | 'time' | 'dns' | 'files' | 'overview' | 'sites' | 'certificates' | 'projects' | 'images' | 'mysql' | 'postgres' | 'statistics'

export const systemTools = {
  check: (feature: ToolFeature) => request<{ missing_tools: string[] }>(`/server/tools/${feature}`, { cache: 'no-store' }),
  install: (feature: ToolFeature) => request<Operation>(`/server/tools/${feature}/install`, { method: 'POST' }),
  operation: (id: string) => request<Operation>(`/operations/${id}`),
}
