import type { DiskExtent, DiskVolume, ServerDisk } from './server-disks-api'

export const MiB = 1024 ** 2

export function diskFilesystems(size: number, missing: string[]) {
  return (['ext4', 'xfs'] as const).filter(fs => !missing.includes(`mkfs.${fs}`) && (fs !== 'xfs' || size >= 300 * MiB))
}

type DiskRow = {
  start: number
  size: number
  name: string
  tone: 'protected' | 'mounted' | 'ready' | 'empty' | 'free'
} & ({ area: DiskExtent; volume?: never } | { volume: DiskVolume; area?: never })

// 图和列表共用物理顺序，分区编号不一定按起始位置递增。
export function diskRows(disk: ServerDisk) {
  const rows: DiskRow[] = disk.volumes.map(volume => ({
    volume, name: volume.path, start: volume.start_bytes, size: volume.size_bytes,
    tone: volume.protection ? 'protected' : volume.mounts.length ? 'mounted' : volume.filesystem ? 'ready' : 'empty',
  }))
  for (const area of disk.free) {
    rows.push({ area, name: '未分配', start: area.start_mib * MiB, size: area.size_mib * MiB, tone: 'free' })
  }
  return rows.sort((a, b) => a.start - b.start)
}

export function partitionSize(value: string, unit: 'GiB' | 'MiB') {
  const size = Number(value) * (unit === 'GiB' ? 1024 : 1)
  return Number.isSafeInteger(size) && size > 0 ? size : 0
}
