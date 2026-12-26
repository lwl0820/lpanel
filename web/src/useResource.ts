import { onMounted, ref, shallowRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { errorText } from './format'

export function useResource<T>(load: () => Promise<T>) {
  const data = shallowRef<T>()
  const loading = ref(true)
  const saving = ref(false)
  const error = ref('')
  async function reload() {
    loading.value = true
    error.value = ''
    try {
      data.value = await load()
    } catch (e) {
      error.value = errorText(e, '读取失败')
    } finally {
      loading.value = false
    }
  }
  async function run(action: () => Promise<unknown>, message: string) {
    if (saving.value) return false
    saving.value = true
    try {
      await action()
      if (message) ElMessage.success(message)
      await reload()
      return true
    } catch (e) {
      ElMessage.error(errorText(e, '操作失败'))
      return false
    } finally {
      saving.value = false
    }
  }
  onMounted(reload)
  return { data, loading, saving, error, reload, run }
}

export async function confirmAction(title: string, message: string, label = '确认') {
  try {
    await ElMessageBox.confirm(message, title, { type: 'warning', confirmButtonText: label, cancelButtonText: '取消' })
    return true
  } catch { return false }
}
