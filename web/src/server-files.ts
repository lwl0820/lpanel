import type { ServerFileEntry } from './server-files-api'

export type FileOrder = 'default' | 'asc' | 'desc'

export function entrySize(entry: ServerFileEntry, sizes: ReadonlyMap<string, number>): number | undefined {
  if (entry.kind === 'file') return entry.size
  if (entry.kind === 'dir') return sizes.get(entry.path)
  return undefined
}

export function orderedEntries(entries: ServerFileEntry[], sizes: ReadonlyMap<string, number>, order: FileOrder): ServerFileEntry[] {
  return [...entries].sort((a, b) => {
    if (order === 'default') return Number(b.kind === 'dir') - Number(a.kind === 'dir')
    const left = entrySize(a, sizes)
    const right = entrySize(b, sizes)
    if (left === undefined) return right === undefined ? 0 : 1
    if (right === undefined) return -1
    return order === 'asc' ? left - right : right - left
  })
}

export function selectionSize(entries: ServerFileEntry[], sizes: ReadonlyMap<string, number>) {
  let bytes = 0
  let unknown = 0
  for (const entry of entries) {
    const size = entrySize(entry, sizes)
    if (size === undefined) unknown++
    else bytes += size
  }
  return { bytes, unknown }
}
