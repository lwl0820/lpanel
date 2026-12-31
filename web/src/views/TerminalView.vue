<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElButton, ElDialog, ElForm, ElFormItem, ElOption, ElSelect } from 'element-plus'
import { nodeID } from '../api'
import { nodeRequest, nodes, type DockerContainer } from '../nodes-api'
import { errorText } from '../format'
import { useMonitorPoll } from '../useMonitorPoll'
import AppIcon from '../components/AppIcon.vue'
import PageHeader from '../components/PageHeader.vue'
import TerminalPane from '../components/TerminalPane.vue'

interface Session { id: number; node: string; container: string; name: string; shell: string; status: string }
const route = useRoute()
const { data, error, paused } = useMonitorPoll(nodes.list, '读取节点失败')
const servers = computed(() => [{ id: '', name: '主面板', state: 'online' }, ...(data.value?.nodes ?? [])])
const serverName = (id: string) => servers.value.find(item => item.id === id)?.name || id
const tabs = ref<Session[]>([])
const active = ref(0)
let nextID = 0
const adding = ref(false)
const node = ref(nodeID)
const container = ref('')
const shell = ref('bash')
const containers = ref<DockerContainer[]>([])
const dockerError = ref('')
const loading = ref(false)
watch([adding, node], async ([open, id], _, cleanup) => {
  if (!open) return
  container.value = ''
  containers.value = []
  dockerError.value = ''
  loading.value = true
  const controller = new AbortController()
  cleanup(() => controller.abort())
  try {
    const items = await nodeRequest<DockerContainer[]>(id, '/server/containers', { signal: controller.signal })
    containers.value = items.filter(c => c.State === 'running')
  } catch (e) {
    if (!controller.signal.aborted) dockerError.value = errorText(e, '读取容器失败')
  } finally { if (!controller.signal.aborted) loading.value = false }
})
function openSession(name = '') {
  const id = ++nextID
  tabs.value.push({ id, node: node.value, container: container.value, name, shell: shell.value, status: '连接中' })
  active.value = id
  adding.value = false
}
function newTab() {
  node.value = tabs.value.find(t => t.id === active.value)?.node ?? nodeID
  shell.value = 'bash'
  adding.value = true
}
function close(i: number) {
  const [removed] = tabs.value.splice(i, 1)
  if (removed.id === active.value) active.value = tabs.value[Math.min(i, tabs.value.length - 1)]?.id || 0
}
onDeactivated(() => { paused.value = true })
onActivated(() => {
  paused.value = false
  if (route.query.container && route.query.container !== container.value) {
    const existing = tabs.value.find(tab => tab.node === nodeID && tab.container === route.query.container)
    if (existing) active.value = existing.id
    else openTarget()
  }
})
onMounted(openTarget)
function openTarget() {
  node.value = nodeID
  container.value = String(route.query.container || '')
  shell.value = container.value ? 'sh' : 'bash'
  openSession(String(route.query.name || ''))
}
</script>

<template>
  <div class="page terminal">
    <PageHeader title="终端">
      <el-button type="primary" @click="newTab"><AppIcon name="plus"/>新建终端</el-button>
    </PageHeader>
    <div v-if="tabs.length" class="tabs">
      <div v-for="(tab,i) in tabs" :key="tab.id" class="session" :class="{ active: tab.id === active }">
        <button class="inline" :aria-pressed="tab.id === active" @click="active = tab.id">
          <span class="dot" :class="{ online: tab.status === '已连接' }" :title="tab.status"/>
          {{ serverName(tab.node) }} · {{ tab.name || tab.shell }} {{ tab.id }}
        </button>
        <button class="icon-btn" :aria-label="'关闭终端 ' + tab.id" @click="close(i)"><AppIcon name="x"/></button>
      </div>
    </div>
    <div v-else class="panel state"><h3>所有终端已关闭</h3><button class="link" @click="newTab">打开新终端</button></div>
    <TerminalPane v-for="tab in tabs" v-show="active === tab.id" :key="tab.id" :node="tab.node" :shell="tab.shell"
      :container="tab.container" :visible="active === tab.id" @status="tab.status = $event"/>
    <el-dialog v-model="adding" title="新建终端" width="460px">
      <el-form label-position="top" @submit.prevent="openSession(containers.find(c => c.ID === container)?.Names)">
        <el-form-item label="服务器">
          <el-select v-model="node" filterable><el-option v-for="item in servers" :key="item.id" :label="item.name" :value="item.id" :disabled="item.state !== 'online'"/></el-select>
          <p v-if="error" class="form-error">{{ error }}</p>
        </el-form-item>
        <el-form-item label="运行环境">
          <el-select v-model="container" filterable :loading="loading" @change="shell = container ? 'sh' : 'bash'">
            <el-option label="服务器" value=""/><el-option v-for="c in containers" :key="c.ID" :value="c.ID" :label="'容器 · ' + c.Names"/>
          </el-select>
          <p v-if="dockerError" class="hint">容器不可用，仍可使用服务器终端。{{ dockerError }}</p>
        </el-form-item>
        <el-form-item label="Shell">
          <div class="segments"><button v-for="item in ['bash','sh']" :key="item" type="button" :aria-pressed="shell === item" @click="shell = item">{{ item }}</button></div>
        </el-form-item>
        <el-button type="primary" native-type="submit">连接</el-button>
      </el-form>
    </el-dialog>
  </div>
</template>

<style scoped>
.terminal { gap: var(--gap); }
.terminal :deep(.console) { flex: 1; min-height: 0; }
.tabs { display: flex; flex: none; gap: 8px; overflow-x: auto; }
.session { display: flex; align-items: center; gap: 5px; padding-left: 12px; white-space: nowrap; border-radius: 9px; border: 1px solid var(--line); background: var(--surface); color: var(--secondary); }
.session.active { border-color: var(--accent); color: var(--accent); background: var(--tint); }
.session .inline { height: 100%; gap: 7px; color: inherit; }
.dot { width: 7px; height: 7px; border-radius: 50%; background: var(--muted); }
.dot.online { background: #12ad81; }
</style>
