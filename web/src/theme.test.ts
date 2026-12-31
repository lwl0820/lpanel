import { effectScope, nextTick } from 'vue'
import { expect, test, vi } from 'vitest'
import { darkMode, initTheme, toggleTheme } from './theme'

test('只读取通用明暗偏好，切换后同步到页面和本地存储', async () => {
  const root = { classList: { toggle: vi.fn() } }
  const localStorage = { getItem: vi.fn(() => 'light'), setItem: vi.fn() }
  vi.stubGlobal('document', { documentElement: root, querySelector: () => null })
  vi.stubGlobal('window', { localStorage, matchMedia: () => ({ matches: true }) })
  const scope = effectScope()
  try {
    scope.run(initTheme)
    expect(localStorage.getItem.mock.calls).toEqual([['lpanel-theme']])
    expect(darkMode.value).toBe(false)
    toggleTheme()
    await nextTick()
    expect(root.classList.toggle).toHaveBeenLastCalledWith('dark', true)
    expect(localStorage.setItem).toHaveBeenCalledWith('lpanel-theme', 'dark')
  } finally {
    scope.stop()
    darkMode.value = false
    vi.unstubAllGlobals()
  }
})
