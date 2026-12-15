import { expect, test } from 'vitest'
import type { DiskVolume, ServerDisk } from './server-disks-api'
import { diskFilesystems, diskRows, MiB, partitionSize } from './server-disks'

test('按实际位置穿插未分配空间，保留每段独立的起始位置', () => {
  const volume: DiskVolume = {
    path: '/dev/sdb3', start_bytes: 128 * MiB, size_bytes: 128 * MiB, filesystem: 'ext4',
    uuid: '', part_uuid: '', label: '', mounts: [], configured: '', managed: false, protection: '', actions: ['mount'],
  }
  const disk: ServerDisk = {
    path: '/dev/sdb', model: '', serial: '', size_bytes: 1024 * MiB, table: 'gpt', table_lock: '', version: 'v1',
    volumes: [{ ...volume, path: '/dev/sdb1', start_bytes: 512 * MiB, mounts: ['/data'] }, volume],
    free: [{ start_mib: 1, size_mib: 127 }, { start_mib: 256, size_mib: 256 }],
  }
  const rows = diskRows(disk)
  expect(rows.map(row => [row.name, row.start / MiB, row.size / MiB])).toEqual([
    ['未分配', 1, 127], ['/dev/sdb3', 128, 128], ['未分配', 256, 256], ['/dev/sdb1', 512, 128],
  ])
  expect(rows[2].area).toBe(disk.free[1])
})

test('格式化只开放已安装且容量足够的文件系统', () => {
  expect(diskFilesystems(512 * MiB, ['mkfs.xfs'])).toEqual(['ext4'])
  expect(diskFilesystems(300 * MiB, ['mkfs.ext4'])).toEqual(['xfs'])
  expect(diskFilesystems(300 * MiB - 1, ['mkfs.ext4'])).toEqual([])
  expect(diskFilesystems(512 * MiB, ['mkfs.ext4', 'mkfs.xfs'])).toEqual([])
})

test('自定义容量不悄悄取整或截断', () => {
  expect(partitionSize('1.5', 'GiB')).toBe(1536)
  expect(partitionSize('1.5', 'MiB')).toBe(0)
  expect(partitionSize('0.001', 'GiB')).toBe(0)
  expect(partitionSize('', 'GiB')).toBe(0)
})
