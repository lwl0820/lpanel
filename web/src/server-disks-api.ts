import { request, type Operation } from './api'

export type VolumeAction = 'mount' | 'unmount' | 'format' | 'delete'
export type DiskAction = 'create' | VolumeAction

export interface DiskVolume {
  path: string
  start_bytes: number
  size_bytes: number
  filesystem: string
  label: string
  uuid: string
  part_uuid: string
  mounts: string[]
  configured: string
  managed: boolean
  protection: string
  actions: VolumeAction[]
}

export interface DiskExtent {
  start_mib: number
  size_mib: number
}

export interface ServerDisk {
  path: string
  model: string
  serial: string
  size_bytes: number
  table: string
  table_lock: string
  volumes: DiskVolume[]
  free: DiskExtent[]
  version: string
}

export type DiskEdit =
  | { action: 'create'; disk: ServerDisk; area: DiskExtent }
  | { action: VolumeAction; disk: ServerDisk; volume: DiskVolume }

export type DiskInput = DiskExtent | {
  path: string
  filesystem?: 'ext4' | 'xfs'
  confirmed?: boolean
  mount_point?: string
  auto_mount?: boolean
}

export const serverDisks = {
  list: () => request<{ disks: ServerDisk[]; missing_tools?: string[] }>('/server/disks'),
  change: (disk: ServerDisk, action: DiskAction, input: DiskInput) => request<Operation>(`/server/disks/${action}`, {
    method: 'POST', body: JSON.stringify({ disk: disk.path, version: disk.version, ...input }),
  }),
  operation: (id: string) => request<Operation>(`/operations/${id}`),
}
