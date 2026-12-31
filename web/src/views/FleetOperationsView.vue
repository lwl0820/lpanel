<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElMessage, ElOption, ElSelect, ElSwitch } from 'element-plus'
import { sourceKinds, type BackupOptions } from '../backup-api'
import { engines, type DatabaseServer } from '../database-api'
import { fleet, fleetActions, type FleetPreview, type FleetRequest } from '../fleet-api'
import { nodeRequest, nodes } from '../nodes-api'
import { errorText, formatBytes } from '../format'
import { useMonitorPoll } from '../useMonitorPoll'
import AppIcon from '../components/AppIcon.vue'
import BackupSourceFields from '../components/BackupSourceFields.vue'
import FilterField from '../components/FilterField.vue'
import FleetHistory from '../components/FleetHistory.vue'
import PageHeader from '../components/PageHeader.vue'
import TaskActionFields from '../components/TaskActionFields.vue'

const route = useRoute()
const { data, error, refresh } = useMonitorPoll(nodes.list, '读取节点失败')
const servers = computed(() => [
  { id: '', name: '主面板', hostname: data.value?.local.hostname || '', address: '', state: 'online', group: '', tags: '', note: '' },
  ...(data.value?.nodes.filter(n => n.state === 'online' || n.state === 'offline') || []),
])
const nameOf = (id: string) => servers.value.find(s => s.id === id)?.name || '未知节点'
const kind = String(route.query.kind || 'site')
const action = String(route.query.action || 'transfer')
const input = ref<FleetRequest>({
  action: Object.hasOwn(fleetActions, action) ? action as FleetRequest['action'] : 'transfer',
  targets: String(route.query.targets || '').split(',').filter(Boolean).map(id => id === 'local' ? '' : id),
  batch_size: 1, source: String(route.query.source || ''),
  item: {
    kind: Object.hasOwn(sourceKinds, kind) ? kind as FleetRequest['item']['kind'] : 'site',
    resource: String(route.query.resource || ''), database: String(route.query.database || ''), pause: false,
  },
  options: { path: '', database: '', deploy: false, overwrite: false }, connections: {},
  task: { kind: 'script', target: '', days: 30 }, project: { name: '', compose: '', environment: '' }, content: '',
})
const history = ref(route.query.tab === 'history')
const options = shallowRef<BackupOptions>()
const archive = computed(() => input.value.item.kind === 'backup' ? options.value?.archives.find(b => b.id === input.value.item.resource) : undefined)
const resource = computed(() => input.value.item.kind === 'backup' ? archive.value?.kind : input.value.item.kind)
const dbEngine = computed(() => archive.value?.engine || options.value?.databases.find(d => d.id === input.value.item.resource)?.engine)
const file = ref<globalThis.File>()
const dbOptions = ref<Record<string, DatabaseServer[]>>({})
const dbErrors = ref<Record<string, string>>({})
const query = ref('')
const group = ref('')
const groups = computed(() => [...new Set(servers.value.map(s => s.group).filter(Boolean))])
const transferable = computed(() => input.value.action === 'transfer' && !['backup', 'file'].includes(input.value.item.kind))
const targets = computed(() => servers.value.filter(s => {
  if (input.value.action === 'upgrade' && !s.id) return false
  if (transferable.value && s.id === input.value.source) return false
  if (group.value && s.group !== group.value) return false
  return [s.name, s.tags, s.hostname, s.address, s.note].join(' ').toLowerCase().includes(query.value.trim().toLowerCase())
}))
const working = ref(false)
const preview = shallowRef<FleetPreview>()
const review = ref(false)
const conflicts = computed(() => preview.value?.targets.some(t => t.conflicts?.length))
const blocked = computed(() => preview.value?.targets.some(t => t.error) || (conflicts.value && !input.value.options.overwrite))

watch([transferable, () => input.value.source], () => {
  if (transferable.value) input.value.targets = input.value.targets.filter(id => id !== input.value.source)
})
watch(() => input.value.item.kind, () => {
  input.value.options = { path: '', deploy: false, overwrite: false, database: '' }
})
watch(() => [input.value.action, resource.value, dbEngine.value, input.value.item.resource, ...input.value.targets], async (_, _previous, cleanup) => {
  if (input.value.action !== 'transfer' || resource.value !== 'database' || !dbEngine.value) return
  const controller = new AbortController()
  cleanup(() => controller.abort())
  const engine = dbEngine.value
  await Promise.all(input.value.targets.map(async id => {
    dbErrors.value[id] = ''
    try {
      const connections = await nodeRequest<DatabaseServer[]>(id, '/server/databases', { signal: controller.signal })
      if (controller.signal.aborted) return
      const list = dbOptions.value[id] = connections.filter(c => c.engine === engine)
      if (!list.some(c => c.id === input.value.connections[id])) {
        input.value.connections[id] = list.find(c => c.id === archive.value?.connection)?.id || (list.length === 1 ? list[0].id : '')
      }
    } catch (e) {
      if (!controller.signal.aborted) dbErrors.value[id] = errorText(e, '读取数据库连接失败')
    }
  }))
}, { immediate: true })

function chooseAction(key: FleetRequest['action']) {
  if (key === input.value.action) return
  input.value.action = key
  if (key === 'upgrade') input.value.targets = input.value.targets.filter(Boolean)
  input.value.options = { path: '', deploy: false, overwrite: false, database: '' }
  file.value = undefined
}
function chooseFile(e: globalThis.Event) {
  file.value = (e.target as globalThis.HTMLInputElement).files?.[0]
  if (file.value && input.value.options.path.endsWith('/')) input.value.options.path += file.value.name
}
function selectAll() {
  input.value.targets = [...new Set([...input.value.targets, ...targets.value.filter(t => t.state === 'online').map(t => t.id)])]
}
function details(): FleetRequest {
  const f = input.value
  return {
    ...f, batch_size: Number(f.batch_size), content: f.action === 'config' ? f.content : '',
    task: { ...f.task, days: Number(f.task.days), target: f.action === 'task' ? f.task.target : '' },
    project: f.action === 'deploy' ? f.project : { name: '', compose: '', environment: '' },
    source: f.action === 'transfer' ? f.source : '',
    item: f.action === 'transfer' ? f.item : { kind: 'site', resource: '', database: '', pause: false },
    connections: f.action === 'transfer' && resource.value === 'database' ? Object.fromEntries(f.targets.map(id => [id, f.connections[id]])) : {},
  }
}
async function check() {
  if (input.value.action === 'upload' && !file.value) return ElMessage.warning('请选择上传文件')
  if (input.value.action === 'transfer' && resource.value === 'database' && input.value.targets.some(id => !input.value.connections[id])) {
    return ElMessage.warning('请为每台目标服务器选择数据库连接')
  }
  working.value = true
  input.value.options.overwrite = false
  try {
    preview.value = await fleet.preview(details())
    review.value = true
  } catch (e) { ElMessage.error(errorText(e, '预检失败')) }
  finally { working.value = false }
}
async function submit() {
  if (blocked.value || !preview.value) return
  working.value = true
  try {
    await fleet.run(details(), file.value)
    ElMessage.success('已提交，可在执行记录中查看进度')
    review.value = false
    history.value = true
    file.value = undefined
  } catch (e) { ElMessage.error(errorText(e, '提交操作失败')) }
  finally { working.value = false }
}
</script>

<template>
  <div class="page">
    <PageHeader title="批量运维">
      <div class="segments"><button :aria-pressed="!history" @click="history = false">新建操作</button><button :aria-pressed="history" @click="history = true">执行记录</button></div>
    </PageHeader>
    <FleetHistory v-if="history"/>
    <template v-else>
      <p v-if="error" class="banner bad">{{ error }}<button class="link" @click="refresh">重试</button></p>
      <div><div class="segments"><button v-for="(label,key) in fleetActions" :key="key" :aria-pressed="input.action === key" @click="chooseAction(key)">{{ label }}</button></div></div>
      <el-form class="operation" label-position="top" @submit.prevent="check">
        <section class="panel">
          <div class="panel-h"><h2><AppIcon name="edit"/>{{ fleetActions[input.action] }}</h2></div>
          <div class="panel-b">
            <template v-if="input.action === 'transfer'">
              <el-form-item label="来源服务器">
                <el-select v-model="input.source" filterable :empty-values="[null, undefined]">
                  <el-option v-for="s in servers" :key="s.id" :value="s.id" :label="s.name" :disabled="s.state !== 'online'"/>
                </el-select>
              </el-form-item>
              <BackupSourceFields v-model="input.item" transfer :server="input.source" @options="options = $event"/>
              <el-form-item v-if="resource === 'project'" label="目标机部署">
                <el-switch v-model="input.options.deploy" active-text="写入后部署并启动项目"/>
              </el-form-item>
              <el-form-item v-else-if="resource === 'file' || resource === 'site' || resource === 'volume'" :label="resource === 'volume' ? '目标卷名' : '目标路径'">
                <el-input v-model="input.options.path" :placeholder="resource === 'file' ? '含文件名的完整路径，留空使用原路径' : '留空使用默认位置或原名称'"/>
              </el-form-item>
              <template v-else-if="resource === 'database'">
                <el-form-item label="目标库名"><el-input v-model="input.options.database" :placeholder="'留空使用原库名 ' + (archive?.database || input.item.database)"/></el-form-item>
                <el-form-item v-for="id in input.targets" :key="id" :label="nameOf(id) + ' · 目标数据库连接'" required>
                  <el-select v-model="input.connections[id]" placeholder="选择目标机的连接">
                    <el-option v-for="s in dbOptions[id]" :key="s.id" :value="s.id" :label="s.name + ' · ' + engines[s.engine]"/>
                  </el-select>
                  <p v-if="dbErrors[id]" class="form-error">{{ dbErrors[id] }}</p>
                  <p v-else-if="dbOptions[id]?.length === 0" class="hint">请先在目标机的数据库页面添加同类型连接。</p>
                </el-form-item>
              </template>
              <p class="hint">源数据会保留。复制网站或应用后，请核对域名解析和证书续期。</p>
            </template>
            <template v-else-if="input.action === 'deploy'">
              <el-form-item label="项目名称" required><el-input v-model="input.project.name"/></el-form-item>
              <el-form-item label="compose.yaml" required><el-input v-model="input.project.compose" type="textarea" :rows="9" class="mono-input" placeholder="粘贴 Docker Compose 配置"/></el-form-item>
              <el-form-item label="环境变量 .env"><el-input v-model="input.project.environment" type="textarea" :rows="3" class="mono-input" placeholder="每行一个 KEY=value"/></el-form-item>
              <p class="hint">将配置写入所选服务器，执行部署并启动容器。已有项目及其数据可在迁移与恢复中复制。</p>
            </template>
            <template v-else-if="input.action === 'upload' || input.action === 'config'">
              <el-form-item v-if="input.action === 'upload'" label="本地文件" required>
                <input type="file" @change="chooseFile"/>
                <p v-if="file" class="hint">{{ formatBytes(file.size) }}</p>
              </el-form-item>
              <el-form-item label="目标文件完整路径" required><el-input v-model="input.options.path" placeholder="例如 /srv/app/service.conf"/></el-form-item>
              <el-form-item v-if="input.action === 'config'" label="文件完整内容" required>
                <el-input v-model="input.content" type="textarea" :rows="11" class="mono-input" placeholder="写入相同的配置内容"/>
              </el-form-item>
              <p class="hint">将使用相同路径写入所选服务器。覆盖时保留原文件权限，新文件仅服务账号可读写。</p>
            </template>
            <TaskActionFields v-else-if="input.action === 'task'" v-model="input.task" batch/>
            <template v-else>
              <p>逐批检查从面板版本，并升级到各自配置的仓库最新版本。</p>
              <p class="hint">升级会短暂断开节点连接。当前批次返回结果后，才会开始下一批。已是最新版本的节点会跳过。</p>
            </template>
          </div>
        </section>
        <section class="panel">
          <div class="panel-h"><h2><AppIcon name="server"/>目标服务器 <span class="tag">已选 {{ input.targets.length }} 台</span></h2>
            <div class="actions"><button type="button" class="link" @click="selectAll">选中筛选结果</button><button type="button" class="link" @click="input.targets = []">清空</button></div>
          </div>
          <div class="panel-b">
            <div class="actions filter"><FilterField v-model="query" placeholder="名称、地址、标签或备注"/>
              <el-select v-if="groups.length" v-model="group" clearable filterable placeholder="全部分组" aria-label="按分组选择"><el-option v-for="g in groups" :key="g" :value="g" :label="g"/></el-select>
            </div>
            <div class="choices">
              <label v-for="s in targets" :key="s.id" :class="{ selected: input.targets.includes(s.id) }">
                <input v-model="input.targets" type="checkbox" :value="s.id" :disabled="s.state !== 'online' && !input.targets.includes(s.id)"/>
                <span><strong>{{ s.name }}</strong><span class="sub">{{ [s.address || s.hostname, s.group, s.tags].filter(Boolean).join(' · ') }}</span></span>
                <span v-if="s.state !== 'online'" class="pill bad">离线</span>
              </label>
              <p v-if="!targets.length" class="hint">暂无匹配的目标服务器。<router-link to="/nodes" class="link">前往节点管理</router-link></p>
            </div>
            <el-form-item label="每批台数"><el-input v-model.number="input.batch_size" type="number" min="1" step="1"/>
              <p class="hint">按勾选顺序分批，同一批内同时执行。</p></el-form-item>
            <el-button native-type="submit" type="primary" :loading="working" :disabled="!input.targets.length">预检并核对目标<AppIcon name="arrow"/></el-button>
          </div>
        </section>
      </el-form>
    </template>
    <el-dialog v-model="review" title="确认操作和影响范围" width="650px" :close-on-click-modal="false" :show-close="!working">
      <template v-if="preview">
        <p><strong>{{ preview.label }} · 共 {{ preview.targets.length }} 台</strong></p>
        <p v-if="input.action === 'transfer'" class="hint">从 {{ nameOf(input.source) }} 复制，源数据会保留。</p>
        <p v-else-if="input.action === 'upload' && file" class="hint">{{ file.name }} · {{ formatBytes(file.size) }}</p>
        <pre v-else-if="input.action === 'task'">{{ input.task.target }}</pre>
        <pre v-else-if="input.action === 'config'">{{ input.content || '将写入空文件' }}</pre>
        <div class="review">
          <div v-for="t in preview.targets" :key="t.id" class="target">
            <b>第 {{ t.batch }} 批 · {{ t.name }}</b>
            <p v-if="t.error" class="form-error">{{ t.error }}</p>
            <p v-for="(line,index) in t.impact" :key="index">{{ line }}</p>
            <p v-for="(line,index) in t.conflicts" :key="'c' + index" class="danger">{{ line }}</p>
          </div>
        </div>
        <label v-if="conflicts" class="overwrite"><input v-model="input.options.overwrite" type="checkbox"/>我已核对上述冲突，允许覆盖列出的目标内容</label>
      </template>
      <template #footer>
        <el-button :disabled="working" @click="review = false">返回调整</el-button>
        <el-button :type="conflicts ? 'danger' : 'primary'" :loading="working" :disabled="blocked" @click="submit">确认执行</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.operation { min-height: 0; overflow: auto; display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); align-items: start; gap: var(--gap); }
.filter :deep(.query-field) { flex: 1 1 190px; width: auto; }
.filter .el-select { max-width: 144px; }
.choices { margin: 14px 0; max-height: 385px; overflow: auto; display: grid; gap: 7px; }
.choices label { display: flex; align-items: center; gap: 12px; padding: 10px 12px; border-radius: 9px; border: 1px solid var(--line); cursor: pointer; }
.choices label.selected { background: var(--selected); border-color: var(--accent); }
.choices label span:first-of-type { flex: 1; min-width: 0; overflow-wrap: anywhere; }
input[type=file] { max-width: 100%; }
.hint, .target, .overwrite { line-height: 1.7; }
.review { max-height: 45vh; overflow: auto; margin: 12px 0; }
.target { padding: 12px; overflow-wrap: anywhere; border-top: 1px solid var(--line); }
.target p { margin: 2px 0; }
.overwrite { display: flex; align-items: center; gap: 10px; color: var(--red); }
pre { max-height: 150px; overflow: auto; margin-top: 10px; }
@media(max-width:980px) { .operation { grid-template-columns: minmax(0, 1fr); } }
</style>
