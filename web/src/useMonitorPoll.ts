import { ref, shallowRef, watch } from 'vue'
import { errorText } from './format'

export function useMonitorPoll<T>(read: (signal: AbortSignal) => Promise<T>, fallback: string) {
  const data = shallowRef<T>()
  const error = ref('')
  const loading = ref(true)
  const paused = ref(false)

  watch(paused, (stopped, _, onCleanup) => {
    if (stopped) return
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined

    async function refresh() {
      try {
        data.value = await read(controller.signal)
        error.value = ''
      } catch (e) {
        if (!controller.signal.aborted) error.value = errorText(e, fallback)
      } finally {
        loading.value = false
        if (!controller.signal.aborted) timer = setTimeout(refresh, 5000)
      }
    }

    void refresh()
    onCleanup(() => {
      controller.abort()
      clearTimeout(timer)
    })
  }, { immediate: true })
  return { data, error, loading, paused }
}
