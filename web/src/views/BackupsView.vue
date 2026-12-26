<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElMessage, ElOption, ElSelect } from 'element-plus'
import { nodeID, request } from '../api'
import { backups, sourceKinds, storageKinds, type BackupPlan, type BackupRecord, type BackupStorage } from '../backup-api'
import { nodes } from '../nodes-api'
import { errorText, formatBytes, formatUnix, formatTime } from '../format'
import { confirmAction, useResource } from '../useResource'
import { useOperation } from '../useOperation'
import { useMonitorPoll } from '../useMonitorPoll'
import AppIcon from '../components/AppIcon.vue'
import BackupSourceFields from '../components/BackupSourceFields.vue'
import ListState from '../components/ListState.vue'
import OperationBanner from '../components/OperationBanner.vue'
import PageHeader from '../components/PageHeader.vue'

const route = useRoute()
const { data, loading, error, run, saving, reload } = useResource(backups.list)
const { operation, label, track, busy } = useOperation(id => request('/operations/' + id))
const servers = useMonitorPoll(nodes.list, '读取节点失败')
const agents = computed(() => servers.data.value?.nodes.filter(n => ['online','offline'].includes(n.state)) ?? [])
const tab = ref('备份计划')
const planOpen = ref(false)
const storageOpen = ref(false)
const selectFile = ref<globalThis.HTMLInputElement>()
const plan = ref<BackupPlan>()
const storage = ref<BackupStorage>()
const query = ref('')
const shown = computed(() => data.value?.records.filter(r => r.name.toLowerCase().includes(query.value.trim().toLowerCase())) ?? [])
const serverName = (id: string) => id ? agents.value.find(n => n.id === id)?.name || '节点已移除' : '本机'
const storageName = (id: string) => id ? data.value?.storage.find(s => s.id === id)?.name || '存储已移除' : '本机磁盘'
const planName = (id: string) => data.value?.plans.find(p => p.id === id)?.name || '原计划已移除'
const restoreURL = (r: BackupRecord) => '/fleet/operations?' + new window.URLSearchParams({
  action: 'transfer', source: nodeID, kind: 'backup', resource: r.id, targets: r.source || nodeID || 'local',
})
function edit(p?: BackupPlan) {
  plan.value = p ? { ...p } : {
    id: '', name: '', source: '', kind: 'site', resource: '', database: '', pause: false, keep: 7, storage: '',
  }
  planOpen.value = true
}
function editStorage(item?: BackupStorage) {
  storage.value = item ? { ...item, secret: '' } : {
    id: '', kind: 's3', name: '', node: '', endpoint: '', prefix: '', region: '', bucket: '', user: '', secret: '',
  }
  storageOpen.value = true
}
onMounted(() => {
  const kind = String(route.query.kind ?? '')
  if (kind && Object.hasOwn(sourceKinds, kind) && kind !== 'backup') {
    edit()
    const db = String(route.query.database || '')
    Object.assign(plan.value!, { kind, resource: String(route.query.resource || ''), database: db, name: db ? db + ' 备份' : '' })
  }
})
async function savePlan() {
  if (await run(() => backups.savePlan({ ...plan.value!, keep: Number(plan.value!.keep) }), '备份计划已保存')) {
    planOpen.value = false
    tab.value = '备份计划'
  }
}
async function saveStorage() {
  if (await run(() => backups.saveStorage(storage.value!), '存储已保存')) storageOpen.value = false
}
async function execute(item: BackupPlan) {
  if (item.kind === 'project' && item.pause && !await confirmAction('暂停容器并备份', '打包期间「' + item.name + '」涉及的容器会暂停服务，完成后恢复。', '继续备份')) return
  try {
    const op = await backups.run(item.id)
    const result = await track(op, '备份 ' + item.name, '备份完成')
    if (result?.status === 'success') tab.value = '备份文件'
    await reload()
  } catch (e) { ElMessage.error(errorText(e, '启动备份失败')) }
}
async function upload() {
  const file = selectFile.value?.files?.[0]
  if (!file) return
  selectFile.value!.value = ''
  if (await run(() => backups.upload(file), '已导入本机，可选择目标恢复')) tab.value = '备份文件'
}
async function remove(type: 'archive' | 'plans' | 'storage', item: BackupPlan | BackupRecord | BackupStorage) {
  const messages = {
    archive: '将同时删除存储中的这份备份文件，无法撤销。',
    plans: '已有备份会保留。引用此计划的定时任务需要在计划任务中调整。',
    storage: '存储中的文件会保留，相关计划、下载和恢复将无法使用。',
  }
  if (await confirmAction('删除「' + item.name + '」', messages[type], '删除')) {
    await run(() => backups.remove(type, item.id), '已删除')
  }
}
</script>

<template>
  <div class="page">
    <PageHeader title="备份与恢复">
      <el-button :loading="loading" @click="reload"><AppIcon v-if="!loading" name="refresh"/>刷新</el-button>
      <input ref="selectFile" hidden type="file" accept=".zip,application/zip" @change="upload"/>
      <el-button :loading="saving" @click="selectFile?.click()"><AppIcon name="upload"/>导入备份</el-button>
      <el-button type="primary" @click="edit()"><AppIcon name="plus"/>新建备份计划</el-button>
    </PageHeader>
    <OperationBanner :operation="operation" :label="label" @close="operation = null"/>
    <div><div class="segments"><button v-for="name in ['备份计划','备份文件','存储位置','执行记录']" :key="name" :aria-pressed="tab === name" @click="tab = name">{{ name }}</button></div></div>
    <ListState :loading="loading && !data" :error="error" @retry="reload">
      <section v-if="data && tab === '备份计划'" class="panel">
        <ListState :loading="false" error="" :empty="!data.plans.length" title="还没有备份计划" icon="archive" description="先选择备份内容和保存位置，再立即执行或设置定时备份。"/>
        <div v-if="data.plans.length" class="tbl-wrap"><table class="rtable">
          <thead><tr><th>计划名称</th><th>来源</th><th>存储位置</th><th>保留份数</th><th>操作</th></tr></thead>
          <tbody><tr v-for="p in data.plans" :key="p.id">
            <td><strong>{{ p.name }}</strong><span class="sub">{{ sourceKinds[p.kind] }} {{ p.database }}</span></td>
            <td data-label="来源">{{ serverName(p.source) }}</td><td data-label="存储位置">{{ storageName(p.storage) }}</td>
            <td data-label="保留份数">{{ p.keep || '不限' }}</td>
            <td><div class="row-act">
              <button class="link" :disabled="busy" @click="execute(p)">立即备份</button>
              <router-link class="link" :to="{ path: '/tasks', query: { backup: p.id, name: '备份 ' + p.name } }">设为定时</router-link>
              <button class="link" @click="edit(p)">编辑</button><button class="link danger" @click="remove('plans', p)">删除</button>
            </div></td>
          </tr></tbody>
        </table></div>
      </section>
      <section v-else-if="data && tab === '备份文件'" class="panel">
        <div class="panel-h"><h2>备份文件 <span class="tag">{{ shown.length }}</span></h2><el-input v-model="query" clearable placeholder="搜索备份名称" class="filter"/></div>
        <ListState :loading="false" error="" :empty="!shown.length" title="没有匹配的备份文件" description="可以导入由 LPanel 生成的 ZIP 备份，或执行已有计划。">
          <div class="tbl-wrap"><table class="rtable">
            <thead><tr><th>备份</th><th>保存时间</th><th>存储位置</th><th>大小</th><th>操作</th></tr></thead>
            <tbody><tr v-for="r in shown" :key="r.id">
              <td><strong>{{ r.name }}</strong><span class="sub">{{ sourceKinds[r.kind] }} · {{ r.plan ? serverName(r.source) : '外部导入' }}</span></td>
              <td data-label="保存时间">{{ formatUnix(r.created) }}</td><td data-label="存储位置">{{ storageName(r.storage) }}</td>
              <td data-label="大小">{{ formatBytes(r.size) }}</td>
              <td><div class="row-act"><a class="link" :href="restoreURL(r)">恢复到…</a><a class="link" :href="backups.downloadURL(r.id)" download>下载</a>
                <button class="link danger" @click="remove('archive', r)">删除</button></div></td>
            </tr></tbody>
          </table></div>
        </ListState>
      </section>
      <section v-else-if="data && tab === '存储位置'" class="panel">
        <div class="panel-h"><h2>存储位置</h2><el-button type="primary" @click="editStorage()"><AppIcon name="plus"/>添加存储</el-button></div>
        <div class="destination"><AppIcon name="disk"/><div><strong>本机磁盘</strong><span class="sub">默认保存到面板目录下的 data/backups</span></div></div>
        <div v-for="s in data.storage" :key="s.id" class="destination"><AppIcon :name="s.kind === 'node' ? 'server' : 'archive'"/>
          <div><strong>{{ s.name }}</strong><span class="sub">{{ storageKinds[s.kind] }} · {{ s.kind === 'node' ? serverName(s.node) : s.endpoint + ' ' + s.bucket }}</span></div>
          <div class="row-act"><button class="link" @click="editStorage(s)">编辑</button><button class="link danger" @click="remove('storage',s)">删除</button></div>
        </div>
      </section>
      <section v-else-if="data" class="panel">
        <div class="panel-h"><h2>手动备份记录</h2><router-link to="/tasks" class="link">查看定时任务<AppIcon name="arrow"/></router-link></div>
        <ListState :loading="false" error="" :empty="!data.recent.length" title="暂无手动备份记录">
          <div v-for="op in data.recent" :key="op.id" class="destination">
            <span class="pill" :class="op.status === 'failed' ? 'bad' : 'ok'">{{ { success: '已完成', failed: '失败', running: '执行中', queued: '等待中' }[op.status] }}</span>
            <div><strong>{{ op.log || planName(op.kind.slice(7)) }}</strong><span v-if="op.error" class="sub danger">{{ op.error }}</span></div>
            <time class="muted">{{ formatTime(op.created_at) }}</time>
          </div>
        </ListState>
      </section>
    </ListState>
    <el-dialog v-model="planOpen" :title="plan?.id ? '编辑备份计划' : '新建备份计划'" width="550px" destroy-on-close :close-on-click-modal="false">
      <el-form v-if="plan" label-position="top" @submit.prevent="savePlan">
        <el-form-item label="计划名称" required><el-input v-model="plan.name" placeholder="例如 每日网站备份"/></el-form-item>
        <el-form-item v-if="!nodeID && agents.length" label="来源服务器">
          <el-select v-model="plan.source" filterable :empty-values="[null, undefined]">
            <el-option label="本机" value=""/><el-option v-for="n in agents" :key="n.id" :value="n.id" :label="n.name" :disabled="n.state !== 'online'"/>
          </el-select>
        </el-form-item>
        <BackupSourceFields v-model="plan" :server="nodeID || plan.source"/>
        <el-form-item label="存储位置">
          <el-select v-model="plan.storage" :empty-values="[null, undefined]">
            <el-option label="本机磁盘" value=""/><el-option v-for="s in data?.storage" :key="s.id" :value="s.id" :label="s.name"/>
          </el-select>
          <button type="button" class="link" @click="editStorage()">添加存储位置</button>
        </el-form-item>
        <el-form-item label="保留份数"><el-input v-model.number="plan.keep" type="number" min="0"/>
          <p class="hint">每次备份成功后移除超出份数的旧文件，填 0 保留全部。</p></el-form-item>
        <div class="actions"><el-button type="primary" native-type="submit" :loading="saving">保存计划</el-button><el-button @click="planOpen = false">取消</el-button></div>
      </el-form>
    </el-dialog>
    <el-dialog v-model="storageOpen" :title="storage?.id ? '编辑存储' : '添加存储'" width="510px" destroy-on-close :close-on-click-modal="false">
      <el-form v-if="storage" label-position="top" @submit.prevent="saveStorage">
        <el-form-item label="名称" required><el-input v-model="storage.name"/></el-form-item>
        <el-form-item label="类型"><el-select v-model="storage.kind" :disabled="!!storage.id">
          <template v-for="(name,kind) in storageKinds" :key="kind"><el-option v-if="kind !== 'node' || !nodeID" :label="name" :value="kind"/></template>
        </el-select></el-form-item>
        <el-form-item v-if="storage.kind === 'node'" label="目标节点" required>
          <el-select v-model="storage.node" filterable><el-option v-for="n in agents" :key="n.id" :label="n.name" :value="n.id"/></el-select>
          <p class="hint">成功后在目标节点的备份文件中也能找到。</p>
        </el-form-item>
        <template v-else>
          <el-form-item label="服务地址" required><el-input v-model="storage.endpoint" :placeholder="storage.kind === 's3' ? 'https://s3.example.com' : 'https://example.com/dav/backups'"/></el-form-item>
          <template v-if="storage.kind === 's3'">
            <el-form-item label="存储桶" required><el-input v-model="storage.bucket"/></el-form-item>
            <el-form-item label="区域"><el-input v-model="storage.region" placeholder="可选"/></el-form-item>
          </template>
          <el-form-item label="目录前缀"><el-input v-model="storage.prefix" placeholder="可选，例如 lpanel"/></el-form-item>
          <el-form-item :label="storage.kind === 's3' ? 'Access Key' : '用户名'"><el-input v-model="storage.user" autocomplete="off"/></el-form-item>
          <el-form-item :label="storage.kind === 's3' ? 'Secret Key' : '密码'"><el-input v-model="storage.secret" show-password type="password" autocomplete="new-password" :placeholder="storage.id ? '留空保留原凭据' : ''"/></el-form-item>
        </template>
        <el-button type="primary" native-type="submit" :loading="saving">保存存储</el-button>
      </el-form>
    </el-dialog>
  </div>
</template>

<style scoped>
.filter { width: min(240px,50%); }
.destination { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; padding: 16px var(--pad); border-top: 1px solid var(--line); }
.destination > div:first-of-type { flex: 1; min-width: 140px; overflow-wrap: anywhere; }
.destination > .icon { color: var(--accent); width: 22px; height: 22px; }
time { font-size: 13px; }
@media(min-width:981px) { th:last-child { width: 252px; } }
</style>
