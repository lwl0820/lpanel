import { expect, test } from 'vitest'
import { formatBytes } from './format'
import { orderedEntries, selectionSize } from './server-files'
import type { ServerFileEntry } from './server-files-api'

function entry(name: string, kind: ServerFileEntry['kind'], size = 4096): ServerFileEntry {
  return { name, path: `/目录/${name}`, kind, size, modified_at: '', mode: '644', owner: 'root' }
}

test('选中合计区分空目录和未知大小，按完整路径读取最新结果', () => {
  const empty = entry('空', 'dir')
  const pending = entry('待计算', 'dir')
  const sizes = new Map([[empty.path, 0]])
  expect(selectionSize([empty], sizes)).toEqual({ bytes: 0, unknown: 0 })
  expect(selectionSize([pending], sizes)).toEqual({ bytes: 0, unknown: 1 })

  const selected = [entry('文件', 'file', 10), empty, pending]
  expect(selectionSize(selected, sizes)).toEqual({ bytes: 10, unknown: 1 })
  sizes.set(pending.path, 5)
  expect(selectionSize(selected, sizes)).toEqual({ bytes: 15, unknown: 0 })
})

test('升降序都把未知项放在最后，同大小和未知项保持原顺序', () => {
  const entries = [
    entry('链接', 'link'), entry('大', 'file', 10), entry('未知', 'dir'),
    entry('中', 'file', 5), entry('同大', 'dir'), entry('特殊', 'other'), entry('空', 'dir'),
  ]
  const sizes = new Map([['/目录/同大', 5], ['/目录/空', 0]])
  expect(orderedEntries(entries, sizes, 'asc').map(e => e.name))
    .toEqual(['空', '中', '同大', '大', '链接', '未知', '特殊'])
  expect(orderedEntries(entries, sizes, 'desc').map(e => e.name))
    .toEqual(['大', '中', '同大', '空', '链接', '未知', '特殊'])
  expect(selectionSize(entries, sizes)).toEqual({ bytes: 20, unknown: 3 })
})

test('换算后显示相同时仍按字节数排序', () => {
  const larger = entry('大', 'file', 1572865)
  const smaller = entry('小', 'file', 1572864)
  expect(formatBytes(larger.size)).toBe(formatBytes(smaller.size))
  expect(orderedEntries([larger, smaller], new Map(), 'asc')).toEqual([smaller, larger])
})

test('跨页排序不修改原列表，恢复默认后文件夹优先且组内顺序不变', () => {
  const files = Array.from({ length: 50 }, (_, i) => entry(String(i), 'file', i + 1))
  const first = entry('乙', 'dir')
  const second = entry('甲', 'dir')
  const entries = [...files, first, second]
  const sizes = new Map([[second.path, 0]])
  expect(orderedEntries(entries, sizes, 'asc')).toEqual([second, ...files, first])
  expect(orderedEntries(entries, sizes, 'default')).toEqual([first, second, ...files])
  expect(entries).toEqual([...files, first, second])
})
