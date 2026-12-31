import { ref, watchEffect } from 'vue'

export const layouts = [
  { id: 'sidebar', name: '分组侧栏', detail: '常用工具固定在左侧，其他功能按组展开。' },
  { id: 'top', name: '横向导航', detail: '在顶部切换分类，为表格和文件留出整行空间。' },
  { id: 'workbench', name: '多标签工作台', detail: '在访问过的页面间切换，按需展开底部终端。' },
  { id: 'tree', name: '节点树', detail: '从左侧切换服务器，继续使用当前工具。' },
  { id: 'tasks', name: '待办优先', detail: '在概览先看待处理事项，再查看资源趋势。' },
] as const
export type Layout = typeof layouts[number]['id']
export const layout = ref<Layout>('sidebar')
export const darkMode = ref(false)
const layoutKey = 'lpanel-layout'
const themeKey = () => layout.value === 'workbench' ? 'lpanel-workbench-theme' : 'lpanel-theme'

function readTheme() {
  const saved = window.localStorage.getItem(themeKey())
  darkMode.value = saved ? saved === 'dark' : layout.value === 'workbench' || window.matchMedia('(prefers-color-scheme: dark)').matches
}

export function initTheme() {
  const saved = window.localStorage.getItem(layoutKey)
  layout.value = layouts.find(l => l.id === saved)?.id ?? 'sidebar'
  readTheme()
  const root = document.documentElement
  const color = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
  watchEffect(() => {
    root.dataset.layout = layout.value
    root.classList.toggle('dark', darkMode.value)
    if (color) color.content = window.getComputedStyle(root).getPropertyValue('--canvas').trim()
  })
}

export function selectLayout(id: Layout) {
  layout.value = id
  window.localStorage.setItem(layoutKey, id)
  readTheme()
}

export function toggleTheme() {
  darkMode.value = !darkMode.value
  window.localStorage.setItem(themeKey(), darkMode.value ? 'dark' : 'light')
}
