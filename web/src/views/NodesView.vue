<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElMessage, ElOption, ElSelect, type ButtonInstance } from 'element-plus'
import { nodeHome, nodes, type NodeAction, type NodeResult, type PanelNode } from '../nodes-api'
import { errorText, formatTime } from '../format'
import { useMonitorPoll } from '../useMonitorPoll'
import AppIcon from '../components/AppIcon.vue'
import FilterField from '../components/FilterField.vue'
import ListState from '../components/ListState.vue'
import NodeInstallDialog from '../components/NodeInstallDialog.vue'
import NodeUsage from '../components/NodeUsage.vue'
import PageHeader from '../components/PageHeader.vue'
import RowMenu, { type MenuItem } from '../components/RowMenu.vue'

const { data, error, loading, refresh } = useMonitorPoll(nodes.list, '读取节点失败')
const router = useRouter()
function openFleet(action: 'upgrade' | 'task') {
  void router.push({ path: '/fleet/operations', query: { action, targets: targets.value.map(item => item.id).join(',') } })
}
const items = computed(() => data.value?.nodes ?? [])
const states = { online: '在线', offline: '离线', pending: '待接入', expired: '命令过期' }
const filters = { all: '全部', online: '在线', offline: '离线', pending: '待接入' }
const filtersOpen = ref(false)
const filter = ref<keyof typeof filters>('all')
const query = ref('')
const group = ref('')
const groups = computed(() => [...new Set(items.value.map(n => n.group).filter(Boolean))].sort())
const form = ref({ id: '', name: '', group: '', tags: '', note: '' })
const editOpen = ref(false)
async function saveNode() {
  busy.value = true
  try {
    await nodes.edit(form.value)
    editOpen.value = false
    group.value = ''
    refresh()
    ElMessage.success('节点资料已保存')
  } catch (e) {
    ElMessage.error(errorText(e, '保存节点失败'))
  } finally {
    busy.value = false
  }
}
const pending = (item: PanelNode) => item.state === 'pending' || item.state === 'expired'
const visible = computed(() => {
  const term = query.value.trim().toLowerCase()
  return items.value.filter(item =>
    (filter.value === 'all' || filter.value === item.state || (filter.value === 'pending' && pending(item))) &&
    (!group.value || item.group === group.value) &&
    [item.name, item.hostname, item.address, item.group, item.tags, item.note].some(value => value.toLowerCase().includes(term)),
  )
})
const online = computed(() => items.value.filter(item => item.state === 'online').length)
const selected = ref<string[]>([])
const targets = computed(() => visible.value.filter(item => selected.value.includes(item.id)))
const checked = computed(() => targets.value.length > 0 && targets.value.length === visible.value.length)
watch([filter, query, group], () => { selected.value = [] })
const installOpen = ref(false)
const editing = ref<PanelNode>()
function install(item?: PanelNode) {
  editing.value = item
  installOpen.value = true
}
function issued() {
  group.value = ''
  query.value = ''
  filter.value = 'all'
  refresh()
}

const action = ref<NodeAction>('upgrade')
const confirmOpen = ref(false)
const cancelButton = useTemplateRef<ButtonInstance>('cancelButton')
const batch = ref<PanelNode[]>([])
const busy = ref(false)
const results = ref<NodeResult[]>([])
const title = computed(() => action.value === 'delete' ? '删除节点' : '升级节点')
function ask(kind: NodeAction, list: PanelNode[]) {
  batch.value = list
  action.value = kind
  results.value = []
  confirmOpen.value = true
}
function menu(item: PanelNode): MenuItem[] {
  const actions: MenuItem[] = [{ label: '编辑节点', icon: 'edit', onSelect() {
    const { id, name, group, tags, note } = item
    form.value = { id, name, group, tags, note }
    editOpen.value = true
  } }]
  if (!pending(item)) {
    actions.push({ label: '升级节点', icon: 'up', disabled: item.state !== 'online' || item.upgrade?.status === 'running', onSelect: () => ask('upgrade', [item]) })
  }
  actions.push({ label: '删除节点', icon: 'trash', danger: true, onSelect: () => ask('delete', [item]) })
  return actions
}
async function run() {
  if (busy.value) return
  busy.value = true
  try {
    const response = await nodes.batch(action.value, batch.value.map(item => item.id))
    results.value = response.results
    selected.value = []
    if (action.value === 'delete' && results.value.every(r => r.status === 'deleted')) {
      confirmOpen.value = false
      ElMessage.success(`已删除 ${results.value.length} 个节点`)
    }
  } catch (e) {
    ElMessage.error(errorText(e, title.value + '失败'))
  } finally {
    busy.value = false
    refresh()
  }
}
const outcome = computed(() => results.value.map(result => {
  const operation = items.value.find(item => item.id === result.id)?.upgrade
  if (result.status === 'running' && operation && operation.id === result.operation_id) {
    if (operation.status === 'failed') return { status: 'failed', message: operation.error || '升级失败' }
    if (operation.status === 'success') return { status: 'success', message: '升级完成' }
  }
  return result
}))
</script>

<template>
  <div class="page nodes">
    <PageHeader title="节点管理">
      <router-link class="link" to="/fleet">全局总览<AppIcon name="arrow"/></router-link>
      <el-button aria-label="刷新节点" title="刷新节点" :loading="loading" @click="refresh"><AppIcon v-if="!loading" name="refresh"/></el-button>
      <el-button type="primary" @click="install()"><AppIcon name="plus"/>添加节点</el-button>
    </PageHeader>
    <div v-if="error && data" class="banner bad" role="alert"><AppIcon name="alert"/>刷新失败，当前显示上次的状态。{{ error }}</div>
    <section v-if="data" class="panel local">
      <div class="resource-heading">
        <span class="tile"><AppIcon name="server"/></span>
        <div>
          <h2>主面板 <span class="tag ok">本机</span></h2>
          <p class="sub">{{ data.local.hostname }} · {{ data.local.version }} · {{ data.local.arch }}</p>
        </div>
      </div>
      <NodeUsage :summary="data.local.summary"/>
      <router-link class="link" to="/">本机概览<AppIcon name="arrow"/></router-link>
    </section>
    <section class="panel list-panel">
      <div class="panel-h">
        <h2>从节点 <span class="tag">{{ online }} / {{ items.length }} 在线</span></h2>
        <button v-if="items.length" class="link filter-toggle" :aria-expanded="filtersOpen" @click="filtersOpen = !filtersOpen">
          {{ filtersOpen ? '收起筛选' : filter !== 'all' || group || query ? '已筛选' : '筛选' }}<AppIcon :name="filtersOpen ? 'up' : 'down'"/>
        </button>
        <div v-if="items.length" class="list-tools" :class="{ open: filtersOpen }">
          <div class="segments" aria-label="按状态筛选">
            <button v-for="(label,key) in filters" :key="key" :aria-pressed="filter === key" @click="filter = key">{{ label }}</button>
          </div>
          <el-select v-if="groups.length" v-model="group" clearable filterable placeholder="全部分组" aria-label="按分组筛选" style="width: 132px">
            <el-option v-for="g in groups" :key="g" :label="g" :value="g"/>
          </el-select>
          <FilterField v-model="query" placeholder="名称、IP、标签或备注"/>
        </div>
      </div>
      <ListState :loading="loading && !data" :error="data ? '' : error" :empty="!items.length" icon="server" title="还没有从节点"
        description="添加节点后，在另一台服务器上运行安装命令，即可在这里查看用量和管理服务器。" @retry="refresh">
        <div v-if="visible.length" class="batch actions" :class="{ empty: !targets.length }">
          <label class="inline">
            <input type="checkbox" :checked="checked" :indeterminate="!!targets.length && !checked" @change="selected = checked ? [] : visible.map(item => item.id)"/>
            {{ targets.length ? '已选 ' + targets.length + ' 台' : '全选' }}
          </label>
          <el-button size="small" :disabled="busy || !targets.length" @click="openFleet('task')"><AppIcon name="copy"/>批量运维</el-button>
          <el-button size="small" :disabled="busy || !targets.length" @click="openFleet('upgrade')"><AppIcon name="up"/>批量升级</el-button>
          <el-button size="small" type="danger" plain :disabled="busy || !targets.length" @click="ask('delete', targets)"><AppIcon name="trash"/>批量删除</el-button>
        </div>
        <p v-if="!visible.length" class="no-match">没有匹配的节点</p>
        <div v-else class="tbl-wrap">
          <table class="rtable">
            <thead><tr>
              <th>节点</th><th>连接状态</th><th>资源用量</th><th>面板版本</th><th>操作</th>
            </tr></thead>
            <tbody>
              <tr v-for="node in visible" :key="node.id" :class="{ selected: selected.includes(node.id) }">
                <td>
                  <label class="identity">
                    <input v-model="selected" type="checkbox" :value="node.id" :aria-label="'选择 ' + node.name"/>
                    <span><strong>{{ node.name }}</strong><span v-if="node.address" class="sub">{{ node.address }}</span>
                      <span v-if="node.hostname" class="sub">{{ node.hostname }} · {{ node.arch }}</span>
                      <span v-if="node.group || node.tags" class="sub"><span v-if="node.group" class="tag">{{ node.group }}</span> {{ node.tags }}</span>
                      <span v-if="node.note" class="sub">{{ node.note }}</span>
                    </span>
                  </label>
                </td>
                <td data-label="连接状态">
                  <div>
                    <span class="pill" :class="{ ok: node.state === 'online', warn: node.state === 'pending', bad: node.state === 'expired' }">{{ states[node.state] }}</span>
                    <span v-if="node.state === 'offline' && node.last_seen" class="sub">上次在线<br/>{{ formatTime(node.last_seen) }}</span>
                  </div>
                </td>
                <td class="metrics">
                  <NodeUsage v-if="node.state === 'online'" :summary="node.summary"/>
                  <span v-else-if="node.state === 'pending'" class="muted">在目标服务器上运行安装命令</span>
                  <span v-else-if="node.state === 'expired'" class="muted">请重新生成安装命令</span>
                  <span v-else class="muted">—</span>
                </td>
                <td data-label="面板版本">
                  <div>
                    {{ node.version || '—' }}
                    <span v-if="node.upgrade?.status === 'running'" class="sub">正在升级…</span>
                    <span v-else-if="node.upgrade?.status === 'failed'" class="sub danger" :title="node.upgrade.error">升级失败 · {{ node.upgrade.error }}</span>
                    <span v-else-if="node.upgrade?.status === 'success'" class="sub">升级完成</span>
                  </div>
                </td>
                <td>
                  <div class="row-act">
                    <a v-if="node.state === 'online'" class="link" :href="nodeHome(node.id)">进入管理<AppIcon name="arrow"/></a>
                    <button v-else-if="pending(node)" class="link" @click="install(node)">重新生成命令</button>
                    <RowMenu :items="menu(node)" :disabled="busy" :label="node.name + ' 的更多操作'"/>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </ListState>
    </section>
    <NodeInstallDialog v-model:open="installOpen" :target="editing" :items="items" @issued="issued"/>
    <el-dialog v-model="editOpen" title="编辑节点" width="440px" :close-on-click-modal="false">
      <el-form label-position="top" @submit.prevent="saveNode">
        <el-form-item label="名称" required><el-input v-model="form.name"/></el-form-item>
        <el-form-item label="分组">
          <el-select v-model="form.group" clearable filterable allow-create default-first-option placeholder="选择或输入分组后回车">
            <el-option v-for="g in groups" :key="g" :label="g" :value="g"/>
          </el-select>
        </el-form-item>
        <el-form-item label="标签"><el-input v-model="form.tags" placeholder="多个标签用逗号或空格分隔"/></el-form-item>
        <el-form-item label="备注"><el-input v-model="form.note" type="textarea" :rows="3"/></el-form-item>
        <div class="actions"><el-button type="primary" native-type="submit" :loading="busy">保存节点</el-button></div>
      </el-form>
    </el-dialog>
    <el-dialog v-model="confirmOpen" :title="title" width="530px" :close-on-click-modal="false" :close-on-press-escape="!busy" :show-close="!busy"
      @opened="cancelButton?.ref?.focus()">
      <p v-if="results.length" role="status">共 {{ batch.length }} 台，{{ outcome.filter(r => r.status === 'failed').length }} 台失败。{{ outcome.some(r => r.status === 'running') ? '关闭后可在列表查看进度。' : '' }}</p>
      <p v-else-if="action === 'delete'">确定从主面板删除以下 {{ batch.length }} 个节点？连接会立即断开，服务器上的面板、网站和文件都会保留。</p>
      <p v-else>将从各节点的发布仓库检查并安装最新正式版。升级时面板会短暂断开，已部署的业务继续运行。</p>
      <div class="targets">
        <div v-for="(item,i) in batch" :key="item.id">
          <strong>{{ item.name }}</strong>
          <span v-if="outcome[i]" :class="{ danger: outcome[i].status === 'failed' }">{{ outcome[i].message }}</span>
          <span v-else class="muted">{{ states[item.state] }}</span>
        </div>
      </div>
      <template #footer>
        <el-button ref="cancelButton" :disabled="busy" @click="confirmOpen = false">{{ results.length ? '关闭' : '取消' }}</el-button>
        <el-button v-if="!results.length" :type="action === 'delete' ? 'danger' : 'primary'" :loading="busy" @click="run">
          {{ action === 'delete' ? '确认删除' : busy ? '正在检查…' : '检查并升级' }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.filter-toggle { display: none; }
.local { flex: none; display: grid; grid-template-columns: minmax(185px,1fr) minmax(300px,1.5fr) auto; align-items: center; padding: 18px var(--pad); gap: 28px; }
.local h2 { display: flex; gap: 10px; align-items: center; }
.local .tile { width: 46px; height: 46px; }
.batch { padding: 12px var(--pad); }
.batch label { min-width: 75px; }
label { cursor: pointer; }
input[type=checkbox] { margin: 0; width: 16px; height: 16px; flex: none; cursor: pointer; }
.identity { display: flex; align-items: center; gap: 13px; }
.selected > td { background: var(--selected); }
.danger { color: var(--red); }
.metrics { font-size: 13px; }
.targets { display: grid; gap: 10px; margin-top: 16px; padding: 14px; max-height: 40dvh; overflow: auto; background: var(--wash); border-radius: 10px; }
.targets > div { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; overflow-wrap: anywhere; }
.targets span { text-align: right; }
@media(min-width:981px) {
  th:nth-child(1) { width: 22%; }
  th:nth-child(2) { width: 14%; }
  th:nth-child(4) { width: 13%; }
  th:last-child { width: 164px; }
}
@media(max-width:1100px) and (min-width:981px) {
  th, td { padding-inline: 8px; }
  th:last-child { width: 148px; }
}
@media(max-width:980px) {
  .local { grid-template-columns: 1fr auto; gap: 16px; }
  .local > :deep(.usage) { grid-row: 2; grid-column: 1/-1; }
  .batch { border-bottom: 1px solid var(--line); }
  .selected { background: var(--selected); }
  .metrics { margin: 6px 0; }
}
@media(max-width:580px), (max-height:500px) {
  .filter-toggle { display: inline-flex; }
  .list-tools:not(.open),.batch.empty :deep(.el-button) { display: none; }
  .list-tools { width: 100%; gap: 8px; }
  .list-tools :deep(.query-field) { flex: 1 1 130px; width: auto; }
  .batch,.local { padding-block: 9px; }
  .local { gap: 8px; }
  .local .tile { display: none; }
  .batch { gap: 7px; }
  .batch label { min-width: 0; margin-right: auto; }
}
@media(min-width:600px) and (max-height:500px) {
  .local { grid-template-columns: minmax(165px,1fr) minmax(235px,1.5fr) auto; padding-block: 5px; }
  .local > :deep(.usage) { grid-row: 1; grid-column: 2; }
}
@media(max-width:374px) {
  .batch { display: grid; grid-template-columns: 1fr 1fr; }
  .batch label { grid-column: 1 / -1; }
}
</style>
