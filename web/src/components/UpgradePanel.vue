<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { ElAlert, ElButton, ElForm, ElFormItem, ElInput, ElSwitch, ElMessage, ElMessageBox } from 'element-plus'
import { upgrades, type UpgradeState } from '../upgrade-api'
import { nodeID, type Operation } from '../api'
import { errorText, formatTime } from '../format'
import AppIcon from './AppIcon.vue'
// 升级期间面板会重启，请求失败表示正在重连而不是出错，所以不用 waitOperation：
// 每 3 秒轮询，操作 id 存在 sessionStorage，刷新页面后继续跟踪
const state = ref<UpgradeState | null>(null)
const repository = ref('')
const loading = ref(true)
const error = ref('')
const pending = ref<'' | 'save' | 'auto-update' | 'check' | 'install'>('')
const operation = ref<Operation | null>(null)
const storageKey = nodeID ? `lpanel-upgrade-${nodeID}` : 'lpanel-upgrade'
const reconnecting = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined
let active = true
const running = () => operation.value?.status === 'queued' || operation.value?.status === 'running'
function refreshPage() { window.location.reload() }
async function load() {
  try { state.value = await upgrades.status(); repository.value = state.value.repository; error.value = '' } catch (e) { error.value = errorText(e, '读取版本失败') } finally { loading.value = false }
}
onMounted(async () => {
  await load()
  const id = sessionStorage.getItem(storageKey)
  if (id) void poll(id)
})
onUnmounted(() => { active = false; if (timer) clearTimeout(timer) })
async function save() {
  if (pending.value) return
  pending.value = 'save'; error.value = ''
  try { state.value = await upgrades.repository(repository.value.trim()); repository.value = state.value.repository; ElMessage.success('发布仓库已保存') } catch (e) { error.value = errorText(e, '保存失败') } finally { pending.value = '' }
}
async function setAutoUpdate(value: string | number | boolean) {
  pending.value = 'auto-update'
  error.value = ''
  try {
    state.value = await upgrades.setAutoUpdate(value === true)
    ElMessage.success(state.value.auto_update ? '已开启自动更新' : '已关闭自动更新')
  } catch (e) {
    error.value = errorText(e, '保存自动更新设置失败')
  } finally {
    pending.value = ''
  }
}
async function check() {
  pending.value = 'check'; error.value = ''
  try { state.value = await upgrades.check(); if (state.value.available) ElMessage.success(`发现新版本 ${state.value.latest}`); else if (!state.value.error) ElMessage.success('已是最新版本') } catch (e) { error.value = errorText(e, '检查更新失败'); await load() } finally { pending.value = '' }
}
async function install() {
  if (!state.value) return
  try { await ElMessageBox.confirm('升级期间面板会重启并短暂断开连接，已部署的容器和网站不受影响。', `升级到 ${state.value.latest}`, { type: 'warning', confirmButtonText: '开始升级', cancelButtonText: '取消' }) } catch { return }
  pending.value = 'install'; error.value = ''
  try { operation.value = await upgrades.install(); sessionStorage.setItem(storageKey, operation.value.id); void poll(operation.value.id) } catch (e) { error.value = errorText(e, '启动升级失败') } finally { pending.value = '' }
}
async function poll(id: string) {
  if (!active) return
  try {
    operation.value = await upgrades.operation(id); reconnecting.value = false
    if (operation.value.status === 'success' || operation.value.status === 'failed') { sessionStorage.removeItem(storageKey); await load(); return }
  } catch { reconnecting.value = true }
  if (active) timer = setTimeout(() => { void poll(id) }, 3000)
}
</script>
<template>
  <div v-if="loading" class="panel panel-b" role="status">正在读取版本…</div>
  <div v-else class="page">
    <div v-if="operation && running()" class="banner run" role="status">
      <AppIcon class="spin" name="refresh"/>
      <span class="txt">{{ reconnecting ? '正在重新连接面板，连接恢复后会显示升级结果。' : operation.status === 'queued' ? '升级已提交，排队中…' : '正在升级，面板可能暂时断开连接…' }}</span>
    </div>
    <div v-else-if="operation?.status === 'success'" class="banner ok" role="status">
      <AppIcon name="check"/><span class="txt">升级完成，刷新页面以使用新版本。</span><el-button size="small" @click="refreshPage">刷新面板</el-button>
    </div>
    <div v-else-if="operation?.status === 'failed'" class="banner bad" role="alert"><AppIcon name="alert"/>升级失败 · {{ operation.error }}</div>
    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon/>
    <el-alert v-else-if="state && !state.repository" title="请先配置公开发布仓库，再检查更新。" type="info" :closable="false"/>
    <el-alert v-else-if="state?.error" :title="state.error" type="warning" :closable="false"/>
    <div v-if="state" class="settings-grid">
      <section class="summary-box">
        <h2><AppIcon name="logo"/>当前版本</h2>
        <strong>{{ state.current }}</strong>
        <dl class="kv">
          <dt>最新版本</dt><dd>{{ state.latest || '尚未检查' }}</dd>
          <dt>上次检查</dt><dd>{{ state.checked_at ? formatTime(state.checked_at) : '—' }}</dd>
        </dl>
        <div class="actions">
          <el-button :loading="pending === 'check'" :disabled="!state.repository || !!pending || running()" @click="check"><AppIcon v-if="pending !== 'check'" name="refresh"/>检查更新</el-button>
          <el-button v-if="state.available" type="primary" :loading="pending === 'install' || running()" :disabled="!!pending" @click="install">升级到 {{ state.latest }}</el-button>
        </div>
      </section>
      <section class="panel">
        <div class="panel-h"><h2>更新设置</h2></div>
        <div class="panel-b">
          <el-form label-position="top" @submit.prevent="save">
            <el-form-item label="发布仓库" for="repo">
              <el-input id="repo" v-model="repository" class="mono-input" placeholder="owner/repo" spellcheck="false"/>
              <span class="hint">从该 GitHub 仓库的 Releases 检查新版本。</span>
            </el-form-item>
            <el-button native-type="submit" type="primary" :loading="pending === 'save'" :disabled="!!pending">保存仓库</el-button>
          </el-form>
        </div>
        <div class="setting-line panel-f">
          <div>
            <label for="panel-auto-update"><b>自动更新</b></label>
            <p class="hint">开启后，面板在后台检查时会自动安装可用的新正式版。</p>
          </div>
          <el-switch id="panel-auto-update" :model-value="state.auto_update" :loading="pending === 'auto-update'" :disabled="!!pending" @change="setAutoUpdate"/>
        </div>
      </section>
    </div>
    <div v-else><el-button @click="load">重试</el-button></div>
  </div>
</template>

<style scoped>
strong { display: block; font-size: 28px; margin: 12px 0; overflow-wrap: anywhere; }
.kv { gap: 10px 16px; margin-bottom: 24px; }
</style>
