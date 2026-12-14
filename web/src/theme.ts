import { ref, watchEffect } from 'vue'

export const darkMode = ref(false)
const key = 'lpanel-theme'

export function initTheme() {
  const saved = window.localStorage.getItem(key)
  darkMode.value = saved ? saved === 'dark' : window.matchMedia('(prefers-color-scheme: dark)').matches
  const root = document.documentElement
  const color = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
  watchEffect(() => {
    root.classList.toggle('dark', darkMode.value)
    if (color) color.content = window.getComputedStyle(root).getPropertyValue('--canvas').trim()
  })
}

export function toggleTheme() {
  darkMode.value = !darkMode.value
  window.localStorage.setItem(key, darkMode.value ? 'dark' : 'light')
}
