import { shallowRef } from 'vue'
import { hubRequest, nodeID, type Operation } from './api'
import type { MonitorSummary } from './server-monitor-api'

export interface NodeStatus {
  hostname: string
  arch: string
  version: string
  summary: MonitorSummary | null
  upgrade?: Pick<Operation, 'id' | 'status' | 'error'>
}
export interface PanelNode extends NodeStatus {
  id: string
  name: string
  group: string
  tags: string
  note: string
  state: 'pending' | 'expired' | 'online' | 'offline'
  address: string
  last_seen: string
  expires_at?: number
}
export interface NodeCommand { id: string; command: string; expires_at: number }
export type NodeAction = 'delete' | 'upgrade'
export interface NodeResult {
  id: string
  status: 'deleted' | 'running' | 'current' | 'failed'
  message: string
  operation_id?: string
}

export const activeNode = shallowRef<PanelNode>()
export const isRegisteredNode = (node: Pick<PanelNode, 'state'>) => node.state === 'online' || node.state === 'offline'
export const nodeHome = (id: string) => `/node/${id}/`
export function nodeRequest<T>(id: string, path: string, options?: RequestInit) {
  return hubRequest<T>(id ? `/nodes/${id}/proxy${path}` : path, options)
}
export interface DockerContainer { ID: string; Names: string; Image: string; State: string; Status: string; Project: string }
export const currentHost = () => nodeID ? activeNode.value?.address ?? '' : window.location.hostname

export const nodes = {
  edit: (item: Pick<PanelNode, 'id' | 'name' | 'group' | 'tags' | 'note'>) => hubRequest('/nodes/' + item.id, {
    method: 'PUT', body: JSON.stringify(item),
  }),
  list: (signal: AbortSignal) => hubRequest<{ local: NodeStatus; nodes: PanelNode[] }>('/nodes', { signal }),
  issue: (name: string, hub_url: string, id?: string) => hubRequest<NodeCommand>(id ? `/nodes/${id}/command` : '/nodes', {
    method: 'POST', body: JSON.stringify({ name, hub_url }),
  }),
  batch: (action: NodeAction, ids: string[]) => hubRequest<{ results: NodeResult[] }>('/nodes/batch', {
    method: 'POST', body: JSON.stringify({ action, ids }),
  }),
}
