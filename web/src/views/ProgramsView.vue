<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, useTemplateRef, watch } from 'vue'
import { layout } from '../theme'
import { useRoute, useRouter } from 'vue-router'
import { ElButton, ElCheckbox, ElDialog, ElForm, ElFormItem, ElInput, ElOption, ElSelect, ElMessage, ElSwitch } from 'element-plus'
import { bindingMessages, domains } from '../domain-api'
import { errorText, formatBytes } from '../format'
import { programs, type Program, type ProgramAction, type ProgramPort, type ProgramRuntime, type ProgramSettings } from '../programs-api'
import { useOperation } from '../useOperation'
import AppIcon from '../components/AppIcon.vue'
import BindDomainDialog, { type BindPreset, type BindResult } from '../components/BindDomainDialog.vue'
import ListState from '../components/ListState.vue'
import OperationBanner from '../components/OperationBanner.vue'
import PageHeader from '../components/PageHeader.vue'
import RowMenu, { type MenuItem } from '../components/RowMenu.vue'

const statuses = {
  running: { label: '运行中', color: 'ok' },
  stopped: { label: '已停止', color: 'idle' },
  starting: { label: '启动中', color: 'run' },
  stopping: { label: '停止中', color: 'run' },
  failed: { label: '启动失败', color: 'bad' },
  unknown: { label: '状态未知', color: 'warn' },
} satisfies Record<Program['status'], { label: string; color: string }>
const actionLabels = { start: '启动', stop: '停止', restart: '重启' }

const entries = ref<Program[]>([])
const route = useRoute()
const router = useRouter()
const selectedId = ref('')
const programList = useTemplateRef('programList')

const current = computed(() => entries.value.find(item => item.id === selectedId.value))
const loading = ref(true)
watch([selectedId, loading], async () => {
  await nextTick()
  programList.value?.querySelector('[aria-pressed=true]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
})
const listError = ref('')
const dependencyError = ref('')
const detailError = ref('')
const refresh = ref(0)
const runtime = ref<ProgramRuntime>()
const runtimeError = ref('')
const tab = ref('logs')
const settings = reactive<ProgramSettings>({ name: '', entry: '', args: '', run_user: '', autostart: false, autorestart: true })
const saving = ref(false)
const settingsError = ref('')
const pendingAction = ref<ProgramAction>()
const actionError = ref('')

const dialog = ref<'create' | 'copy' | 'delete'>()
const dialogTarget = ref<Program>()
const dialogName = ref('')
const dialogError = ref('')
const submitting = ref(false)
const removeFiles = ref(false)

const bindOpen = ref(false)
const bindPreset = ref<BindPreset>()
const { operation, label: operationLabel, busy: certificateBusy, track } = useOperation(domains.operation)
const { operation: supervisorOperation, track: trackSupervisor } = useOperation(domains.operation)
const installingSupervisor = ref(false)

const menu = computed<MenuItem[]>(() => [
  { label: '复制程序', icon: 'copy', onSelect: () => openDialog('copy') },
  { label: '删除程序', icon: 'trash', danger: true, divided: true, onSelect: () => openDialog('delete') },
])
const status = computed(() => current.value?.status ?? 'unknown')
const transitioning = computed(() => status.value === 'starting' || status.value === 'stopping')
const primaryAction = computed<ProgramAction>(() => status.value === 'running' || status.value === 'starting' ? 'stop' : 'start')
const canRestart = computed(() => !!current.value?.entry && !dependencyError.value && !transitioning.value)
const metrics = computed(() => {
  const sample = status.value === 'running' ? runtime.value : undefined
  return [
    { label: 'PID', value: sample?.pid || (status.value === 'running' && current.value?.pid) || '—' },
    { label: 'CPU', value: sample?.cpu_percent == null ? '—' : `${sample.cpu_percent.toFixed(1)}%` },
    { label: '内存', value: sample?.memory_bytes == null ? '—' : formatBytes(sample.memory_bytes) },
    { label: 'TCP 连接', value: sample?.connections ?? '—' },
  ]
})

function selectProgram(id: string) {
  if (id === selectedId.value) return
  selectedId.value = id
  if (layout.value === 'workbench' && route.path === '/programs') void router.replace({ query: { id: id || undefined } })
  tab.value = 'logs'
}

async function load() {
  loading.value = true
  listError.value = ''
  try {
    const result = await programs.list()
    entries.value = result.programs
    dependencyError.value = result.dependency_error
    if (!current.value) selectProgram(entries.value.find(p => p.id === route.query.id)?.id ?? entries.value[0]?.id ?? '')
  } catch (e) {
    listError.value = errorText(e, '读取程序列表失败')
  } finally {
    loading.value = false
  }
}
onMounted(load)

async function installSupervisor() {
  if (installingSupervisor.value) return
  installingSupervisor.value = true
  try {
    const op = await programs.installSupervisor()
    const result = await trackSupervisor(op, '安装并启动 Supervisor', 'Supervisor 已就绪')
    if (result) await load()
  } catch (e) {
    ElMessage.error(errorText(e, '无法提交 Supervisor 安装操作'))
  } finally {
    installingSupervisor.value = false
  }
}

watch(selectedId, () => {
  runtime.value = undefined
  runtimeError.value = ''
  detailError.value = ''
  settingsError.value = ''
  actionError.value = ''
  if (current.value) {
    const { name, entry, args, run_user, autostart, autorestart } = current.value
    Object.assign(settings, { name, entry, args, run_user, autostart, autorestart })
  }
})

watch([selectedId, refresh], ([id], _, onCleanup) => {
  if (!id) return
  let active = true
  let timer: ReturnType<typeof setTimeout>
  async function poll() {
    const results = await Promise.allSettled([programs.list(), programs.runtime(id)])
    if (!active) return
    const [list, sample] = results
    if (list.status === 'fulfilled') {
      entries.value = list.value.programs
      dependencyError.value = list.value.dependency_error
      detailError.value = ''
      if (!current.value) {
        selectProgram(entries.value[0]?.id ?? '')
        return
      }
    } else {
      detailError.value = errorText(list.reason, '刷新程序状态失败')
    }
    runtime.value = sample.status === 'fulfilled' ? sample.value : undefined
    runtimeError.value = sample.status === 'fulfilled' ? sample.value.message : errorText(sample.reason, '读取运行信息失败')
    timer = setTimeout(poll, 3000)
  }
  onCleanup(() => {
    active = false
    clearTimeout(timer)
  })
  void poll()
})

const logText = ref('')
const logStatus = ref('正在连接…')
const logError = ref('')
const logsNode = useTemplateRef('logsNode')
watch([selectedId, tab], ([id, page], _, onCleanup) => {
  if (!id || page !== 'logs') return
  logText.value = ''
  logStatus.value = '正在连接…'
  logError.value = ''
  const source = new window.EventSource(programs.logsURL(id))
  const receive = (event: { data: string; type: string }) => {
    const node = logsNode.value
    const atEnd = !node || node.scrollHeight - node.scrollTop - node.clientHeight <= 8
    const text = JSON.parse(event.data) as string
    const combined = event.type === 'snapshot' ? text : logText.value + text
    logText.value = combined.slice(-256 * 1024)
    logStatus.value = '跟踪中'
    logError.value = ''
    if (atEnd || event.type === 'snapshot') {
      void nextTick(() => { if (logsNode.value) logsNode.value.scrollTop = logsNode.value.scrollHeight })
    }
  }
  source.addEventListener('snapshot', receive)
  source.addEventListener('append', receive)
  source.addEventListener('log-error', (event: { data: string; type: string }) => {
    logError.value = JSON.parse(event.data) as string
    logStatus.value = '读取失败'
    source.close()
  })
  source.onerror = () => {
    const closed = source.readyState === window.EventSource.CLOSED
    logStatus.value = closed ? '连接已关闭' : '正在重新连接…'
    if (closed && !logError.value) logError.value = '无法连接日志，请切换标签后重试'
  }
  onCleanup(() => source.close())
})

function apply(updated: Program) {
  const index = entries.value.findIndex(item => item.id === updated.id)
  if (index === -1) entries.value.push(updated)
  else entries.value[index] = updated
  refresh.value += 1
}

async function runAction(action: ProgramAction) {
  if (!current.value || pendingAction.value) return
  const id = current.value.id
  pendingAction.value = action
  actionError.value = ''
  try {
    apply(await programs.action(id, action))
  } catch (e) {
    if (selectedId.value === id) actionError.value = errorText(e, `${actionLabels[action]}失败`)
    refresh.value += 1
  } finally {
    pendingAction.value = undefined
  }
}

async function saveSettings() {
  if (!current.value || saving.value) return
  const id = current.value.id
  if (!settings.name.trim() || !settings.run_user.trim()) {
    settingsError.value = '请填写程序名称和运行用户'
    return
  }
  saving.value = true
  settingsError.value = ''
  try {
    const updated = await programs.save(id, { ...settings })
    apply(updated)
    if (selectedId.value === id) {
      const { name, entry, args, run_user, autostart, autorestart } = updated
      Object.assign(settings, { name, entry, args, run_user, autostart, autorestart })
    }
    ElMessage.success('启动设置已保存')
  } catch (e) {
    if (selectedId.value === id) settingsError.value = errorText(e, '保存启动设置失败')
  } finally {
    saving.value = false
  }
}

function openDialog(kind: 'create' | 'copy' | 'delete') {
  dialogTarget.value = current.value
  dialogName.value = kind === 'copy' && current.value ? `${current.value.name} 副本` : ''
  dialogError.value = ''
  removeFiles.value = false
  dialog.value = kind
}

const dialogOpen = computed({
  get: () => !!dialog.value,
  set: (open: boolean) => { if (!open) dialog.value = undefined },
})
const dialogTitle = computed(() => dialog.value === 'delete' ? '删除程序' : dialog.value === 'copy' ? '复制程序' : '新建程序')

async function submitDialog() {
  const kind = dialog.value
  const target = dialogTarget.value
  const name = dialogName.value.trim()
  if (submitting.value || !kind) return
  if (kind !== 'delete' && !name) {
    dialogError.value = '请填写程序名称'
    return
  }
  submitting.value = true
  dialogError.value = ''
  try {
    if (kind === 'delete' && target) {
      await programs.remove(target.id, removeFiles.value)
      entries.value = entries.value.filter(item => item.id !== target.id)
      selectProgram(entries.value[0]?.id ?? '')
      ElMessage.success('程序已删除')
    } else if (kind === 'copy' && target) {
      const result = await programs.copy(target.id, name)
      apply(result.program)
      selectProgram(result.program.id)
      if (result.skipped_links) ElMessage.warning(`程序已复制，跳过了 ${result.skipped_links} 个符号链接`)
      else ElMessage.success('程序已复制')
    } else if (kind === 'create') {
      const created = await programs.create(name)
      apply(created)
      selectProgram(created.id)
      ElMessage.success('程序已创建')
    }
    dialog.value = undefined
  } catch (e) {
    dialogError.value = errorText(e, `${dialogTitle.value}失败`)
  } finally {
    submitting.value = false
  }
}

function bindPort(item: Program, port: ProgramPort) {
  bindPreset.value = { kind: 'program', id: item.id, name: item.name, address: port.address, port: port.port }
  bindOpen.value = true
}

async function bindingDone(result: BindResult) {
  if (result.operation) await track(result.operation, ...bindingMessages(result.operation, result.domain))
  else ElMessage.success('域名已绑定')
}
</script>

<template>
  <div class="page">
    <PageHeader title="程序管理">
      <el-button type="primary" :disabled="loading || !!listError" @click="openDialog('create')"><AppIcon name="plus"/>新建程序</el-button>
    </PageHeader>

    <OperationBanner :operation="operation" :label="operationLabel" @close="operation = null"/>
    <OperationBanner v-if="installingSupervisor || supervisorOperation?.status === 'failed'" :operation="supervisorOperation" label="安装并启动 Supervisor" @close="supervisorOperation = null"/>
    <div v-if="dependencyError && !(installingSupervisor && supervisorOperation?.status === 'running')" class="banner warn" role="alert">
      <AppIcon name="alert"/>
      <div class="txt">
        <strong>Supervisor 未就绪，暂时无法启停程序</strong>
        <p>面板会按需安装 Supervisor，并将服务设为开机自启。</p>
        <details><summary>查看连接详情</summary>{{ dependencyError }}</details>
      </div>
      <el-button type="primary" :loading="installingSupervisor" @click="installSupervisor">安装并启动 Supervisor</el-button>
    </div>

    <div class="programs" :class="{ panel: loading || listError || !entries.length }">
      <ListState :loading="loading" :error="listError" :empty="!entries.length" icon="terminal" title="还没有程序" description="创建程序后，上传程序文件并设置启动方式。" @retry="load">
        <div v-if="current" class="program-layout">
          <nav ref="programList" class="panel program-list" aria-label="程序列表">
            <button v-for="item in entries" :key="item.id" :title="item.name" :aria-pressed="current.id === item.id" @click="selectProgram(item.id)">
              <span class="dot" :class="statuses[item.status].color"/>
              <span class="program-name">{{ item.name }}</span>
              <span class="program-state">{{ statuses[item.status].label }}<template v-if="item.pid"> · {{ item.pid }}</template></span>
            </button>
          </nav>
          <section class="panel runtime">
            <div class="panel-h">
              <div class="program-picker">
                <el-select :model-value="current.id" filterable aria-label="切换程序" @update:model-value="selectProgram">
                  <el-option v-for="item in entries" :key="item.id" :value="item.id" :label="item.name">
                    <span class="choice">{{ item.name }}<span :class="['pill',statuses[item.status].color]">{{ statuses[item.status].label }}</span></span>
                  </el-option>
                </el-select>
                <span :class="['pill',statuses[current.status].color]">{{ statuses[current.status].label }}</span>
              </div>
              <div class="actions">
                <el-button :type="primaryAction === 'start' ? 'primary' : 'default'" :loading="pendingAction === primaryAction"
                  :disabled="!!pendingAction || !!dependencyError || transitioning || (primaryAction === 'start' && !current.entry)" @click="runAction(primaryAction)">
                  <AppIcon :name="primaryAction === 'start' ? 'play' : 'stop'"/>{{ actionLabels[primaryAction] }}
                </el-button>
                <el-button :disabled="!!pendingAction || !canRestart" :loading="pendingAction === 'restart'" @click="runAction('restart')"><AppIcon name="restart"/>重启</el-button>
                <RowMenu :label="current.name + ' 更多操作'" :items="menu" :disabled="!!pendingAction"/>
              </div>
            </div>
            <div class="panel-b">
              <div class="identity">
                <div class="resource-heading">
                  <span class="tile"><AppIcon name="terminal"/></span>
                  <div>
                    <b>{{ current.name }}</b>
                    <p v-if="current.entry" class="mono muted">{{ current.entry }}</p>
                    <button v-else class="link" @click="tab = 'settings'">设置主程序<AppIcon name="arrow"/></button>
                  </div>
                </div>
                <router-link class="link" :to="{ path: '/server/files', query: { path: current.directory } }"><AppIcon name="folder"/>打开目录</router-link>
              </div>
              <p v-if="detailError || actionError || (!dependencyError && current.status_message)" class="program-feedback" :class="{ danger: detailError || actionError || status === 'failed' }" :role="detailError || actionError || status === 'failed' ? 'alert' : 'status'">{{ detailError || actionError || current.status_message }}</p>
              <dl class="program-metrics" aria-label="主进程运行信息">
                <div v-for="metric in metrics" :key="metric.label">
                  <dt>{{ metric.label }}</dt><dd>{{ metric.value }}</dd>
                </div>
              </dl>
              <div class="ports-row">
                <span class="muted">监听端口</span>
                <template v-if="status === 'running' && runtime?.ports.length">
                  <button v-for="port in runtime.ports" :key="port.address + ':' + port.port" class="tag ok" :title="'为 ' + port.address + ' 的 ' + port.port + ' 端口绑定域名'" :aria-label="'为 ' + port.address + ' 的 ' + port.port + ' 端口绑定域名'" :disabled="certificateBusy" @click="bindPort(current, port)">
                    <AppIcon name="link"/>{{ port.address.includes(':') ? '[' + port.address + ']' : port.address }}:{{ port.port }}
                  </button>
                </template>
                <span v-else>—</span>
                <span class="muted">仅统计主进程</span>
              </div>
              <p v-if="runtimeError && runtimeError !== current.status_message && runtimeError !== dependencyError" class="program-feedback" role="status">{{ runtimeError }}</p>
            </div>
          </section>
          <section class="panel inspector">
            <div class="panel-h">
              <div class="segments">
                <button :aria-pressed="tab === 'logs'" @click="tab = 'logs'">运行日志</button>
                <button :aria-pressed="tab === 'settings'" @click="tab = 'settings'">启动设置</button>
              </div>
              <span v-if="tab === 'logs'" class="muted" role="status">{{ logStatus }}</span>
            </div>
            <div v-if="tab === 'logs'" class="logs">
              <p v-if="logError" role="alert" class="banner bad">{{ logError }}</p>
              <pre ref="logsNode" class="program-log" tabindex="0" aria-label="运行日志">{{ logText || (logStatus === '跟踪中' ? '暂无日志' : '') }}</pre>
            </div>
            <div v-else class="panel-b">
              <el-form :model="settings" label-position="top" class="program-settings" @submit.prevent="saveSettings">
                <el-form-item label="程序名称" required><el-input v-model="settings.name" :disabled="saving"/></el-form-item>
                <el-form-item label="主程序（相对路径）">
                  <el-input v-model="settings.entry" class="mono-input" placeholder="例如 bin/server 或 start.sh" :disabled="saving"/>
                  <p class="hint">保存时会为所选文件添加执行权限。脚本需在首行指定解释器。</p>
                </el-form-item>
                <el-form-item label="启动参数">
                  <el-input v-model="settings.args" class="mono-input" placeholder="例如 --port 8080" :disabled="saving"/>
                  <p class="hint">含空格的单个参数请用引号括起来。</p>
                </el-form-item>
                <el-form-item label="运行用户" required>
                  <el-input v-model="settings.run_user" :disabled="saving"/>
                  <p class="hint">使用服务器上已有的非特权用户。更换用户后，请核对已有文件和子目录的读写权限，确保新用户可以进入程序所需目录。</p>
                </el-form-item>
                <el-form-item label="开机自启">
                  <el-switch v-model="settings.autostart" :disabled="saving" aria-label="开机自启"/>
                  <p class="hint">随 Supervisor 启动。请确保系统已启用 Supervisor 服务。</p>
                </el-form-item>
                <el-form-item label="退出后自动重启">
                  <el-switch v-model="settings.autorestart" :disabled="saving" aria-label="退出后自动重启"/>
                  <p class="hint">进程自行退出或崩溃时重新启动，手动停止时保持关闭。</p>
                </el-form-item>
                <p v-if="status === 'running'" class="hint">保存后，重启程序即可应用新设置。</p>
                <p v-if="settingsError" role="alert" class="form-error">{{ settingsError }}</p>
                <el-button type="primary" native-type="submit" :loading="saving">保存设置</el-button>
              </el-form>
            </div>
          </section>
        </div>
      </ListState>
    </div>
  </div>

  <el-dialog v-model="dialogOpen" :title="dialogTitle" width="min(520px, calc(100vw - 32px))" append-to-body :show-close="!submitting" :close-on-click-modal="!submitting" :close-on-press-escape="!submitting">
    <template v-if="dialog === 'delete'">
      <p>删除「{{ dialogTarget?.name }}」会停止程序，并移除托管设置及该程序的域名绑定。</p>
      <p class="hint">默认保留工作目录及其中的文件。</p>
      <el-checkbox v-model="removeFiles" :disabled="submitting">同时删除工作目录及其中的文件</el-checkbox>
      <p class="program-dialog-path mono">{{ dialogTarget?.directory }}</p>
    </template>
    <el-form v-else label-position="top" @submit.prevent="submitDialog">
      <el-form-item label="程序名称" required><el-input v-model="dialogName" :disabled="submitting" autofocus/></el-form-item>
      <p v-if="dialog === 'copy'" class="hint">复制工作目录和启动设置。副本保持停止并关闭开机自启，域名仍归原程序。</p>
    </el-form>
    <p v-if="dialogError" role="alert" class="form-error">{{ dialogError }}</p>
    <template #footer>
      <el-button :disabled="submitting" @click="dialogOpen = false">取消</el-button>
      <el-button :type="dialog === 'delete' ? 'danger' : 'primary'" :loading="submitting" @click="submitDialog">{{ dialog === 'delete' ? '删除' : dialog === 'copy' ? '复制' : '创建' }}</el-button>
    </template>
  </el-dialog>

  <BindDomainDialog v-model:open="bindOpen" :preset="bindPreset" @done="bindingDone"/>
</template>

<style scoped>
.program-picker,.choice,.identity,.ports-row { display: flex; align-items: center; gap: 12px; }
.program-picker { min-width: 0; flex: 1 1 270px; }
.program-picker .el-select { width: min(310px,100%); min-width: 0; }
.choice { justify-content: space-between; }
.identity { flex-wrap: wrap; justify-content: space-between; }
.resource-heading b { font-size: 17px; }
.program-metrics { display: grid; grid-template-columns: repeat(4,minmax(0,1fr)); margin: 12px 0; gap: 12px; }
.program-metrics div { background: var(--wash); border-radius: 8px; padding: 8px 12px; }
dt, .ports-row { color: var(--muted); font-size: 13px; }
dd { font-size: 18px; color: var(--ink); font-weight: 600; overflow-wrap: anywhere; }
.ports-row { flex-wrap: wrap; }
.ports-row .tag { padding: 6px 9px; overflow-wrap: anywhere; }
.ports-row .tag:hover { background: var(--el-color-primary-light-8); }
.ports-row span:last-child { margin-left: auto; }
.program-feedback { margin-top: 12px; overflow-wrap: anywhere; }
.program-log { border-radius: 0 0 var(--radius) var(--radius); padding: var(--pad); min-height: 0; max-height: none; flex: 1; background: #101b28; }
.program-settings { max-width: 760px; }
.program-settings .el-button { margin-top: 14px; }
.program-dialog-path { background: var(--wash); padding: 12px; margin-top: 12px; border-radius: 8px; }
summary { cursor: pointer; }
.programs:not(.panel) { display: flex; flex: 1; min-height: 0; container-type: size; }
.program-layout {
  display: grid; grid-template: 'list runtime' minmax(0,max-content) 'list inspector' minmax(0,1fr) / clamp(185px,18vw,310px) minmax(0,1fr);
  flex: 1; min-height: 0; gap: var(--gap);
}
.program-list { grid-area: list; overflow: auto; }
.program-list button { width: 100%; display: grid; grid-template-columns: auto minmax(0,1fr); align-items: center; text-align: left; gap: 1px 10px; padding: 11px 14px; border-bottom: 1px solid var(--line); }
.program-list button:hover { background: var(--wash); }
.program-list [aria-pressed=true] { background: var(--tint); color: var(--accent); box-shadow: inset 3px 0 var(--accent); }
.program-name { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.program-state { grid-column: 2; color: var(--muted); font-size: 12px; white-space: nowrap; }
.dot { border-radius: 50%; background: var(--tone); width: 7px; height: 7px; }
.runtime { grid-area: runtime; overflow: auto; max-height: 40dvh; }
.runtime .panel-b { padding-block: 10px; }
.inspector { grid-area: inspector; display: flex; flex-direction: column; min-height: 0; overflow: auto; }
.inspector .panel-h { flex: none; padding-block: 8px; }
.inspector .panel-b { overflow: auto; }
.logs { display: flex; flex: 1; min-height: 0; flex-direction: column; }
.logs .banner { max-height: 50%; overflow: auto; }
[data-layout=tasks] .program-list button { padding-block: 15px; }
[data-layout=tasks] .program-log,[data-layout=top] .program-log { color: var(--ink); background: var(--surface); line-height: 1.9; }
[data-layout=workbench] .program-metrics div { display: flex; gap: 10px; align-items: baseline; flex-wrap: wrap; }
[data-layout=workbench] dd { font: 14px var(--mono); }
@media(min-width:981px) and (min-height:610px) {
  [data-layout=top] .program-layout { grid-template: 'list list' auto 'inspector runtime' minmax(0,1fr) / minmax(0,1fr) clamp(300px,25vw,420px); }
  [data-layout=top] .runtime { max-height: none; }
  [data-layout=top] .program-metrics { grid-template-columns: 1fr 1fr; }
  [data-layout=top] .program-picker { flex-basis: 100%; }
  [data-layout=tree] .program-layout { grid-template: 'list' auto 'runtime' minmax(0,max-content) 'inspector' minmax(0,1fr) / minmax(0,1fr); }
  :is([data-layout=top],[data-layout=tree]) .program-list { display: flex; }
  :is([data-layout=top],[data-layout=tree]) .program-list button { width: auto; min-width: 145px; max-width: 240px; flex: 0 0 auto; border-bottom: 0; border-right: 1px solid var(--line); }
  :is([data-layout=top],[data-layout=tree]) .program-list button[aria-pressed=true] { box-shadow: inset 0 -3px var(--accent); }
  [data-layout=tree] .program-state { display: none; }
}
@media(max-width:980px) {
  .program-layout { grid-template: 'runtime' minmax(0,max-content) 'inspector' minmax(0,1fr) / minmax(0,1fr); }
  .program-list { display: none; }
  .program-picker { flex: 1 1 210px; }
  .program-metrics { gap: 6px; margin-block: 8px; }
}
@media(max-height:700px) {
  .runtime { max-height: 33dvh; }
  .program-list button { padding-block: 7px; }
}
@media(max-width:680px) {
  .program-metrics { grid-template-columns: 1fr 1fr; }
  .program-metrics div { padding: 5px 10px; display: flex; justify-content: space-between; flex-wrap: wrap; }
  dd { font-size: 14px; }
}
/* 横屏或展开工作台底栏后，日志与运行信息并排显示。 */
@container (width >= 550px) and (height < 480px) {
  [data-layout] .program-layout { grid-template: 'list inspector runtime' minmax(0,1fr) / clamp(176px,16vw,280px) minmax(0,1fr) clamp(300px,27vw,450px); }
  [data-layout] .program-list { display: block; }
  [data-layout] .runtime { max-height: none; }
  .program-metrics { grid-template-columns: 1fr 1fr; gap: 6px; }
}
@container (550px <= width < 940px) and (height < 480px) {
  [data-layout] .program-layout { grid-template: 'inspector runtime' minmax(0,1fr) / minmax(0,1fr) 46%; }
  [data-layout] .program-list { display: none; }
}
</style>
