import { effectScope, nextTick } from 'vue'
import { expect, test, vi } from 'vitest'
import { darkMode, initTheme, layout, selectLayout, toggleTheme } from './theme'

test('切换工作台保留原明暗偏好，刷新后恢复布局和工作台自己的选择', async () => {
  const saved = new Map([['lpanel-theme', 'light']])
  const root = { dataset: { layout: '' }, classList: { toggle: vi.fn() } }
  vi.stubGlobal('document', { documentElement: root, querySelector: () => null })
  vi.stubGlobal('window', {
    localStorage: { getItem: (key: string) => saved.get(key), setItem: (key: string, value: string) => saved.set(key, value) },
    matchMedia: () => ({ matches: true }),
  })
  const scope = effectScope()
  try {
    scope.run(initTheme)
    expect(layout.value).toBe('sidebar')
    expect(darkMode.value).toBe(false)
    selectLayout('workbench')
    await nextTick()
    expect(root.dataset.layout).toBe('workbench')
    expect(darkMode.value).toBe(true)
    toggleTheme()
    selectLayout('tree')
    expect(darkMode.value).toBe(false)
    toggleTheme()
    selectLayout('workbench')
    expect(darkMode.value).toBe(false)
    scope.stop()
    layout.value = 'sidebar'
    darkMode.value = true
    const reload = effectScope()
    reload.run(initTheme)
    reload.stop()
    expect(layout.value).toBe('workbench')
    expect(darkMode.value).toBe(false)
    expect(saved.get('lpanel-theme')).toBe('dark')
  } finally {
    scope.stop()
    vi.unstubAllGlobals()
  }
})
