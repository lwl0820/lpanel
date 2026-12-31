<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElButton, ElOption, ElSelect } from 'element-plus'
import { readOnly } from '../api'
import { errorText, formatBytes, formatTime } from '../format'
import { linkedResource, resourceKinds, resourcePath, serverURL, transferURL, withHubAlerts, type Inventory, type Resource } from '../inventory'
import { nodes, nodeRequest } from '../nodes-api'
import { useMonitorPoll } from '../useMonitorPoll'
import AppIcon from '../components/AppIcon.vue'
import FilterField from '../components/FilterField.vue'
import ListState from '../components/ListState.vue'
import MetricStrip from '../components/MetricStrip.vue'
import NodeUsage from '../components/NodeUsage.vue'
import PageHeader from '../components/PageHeader.vue'

const route = useRoute()
const query = ref(String(route.query.q || ''))
const board = ref(false)
const filter = ref('all')
const server = ref('*')
const inventoryOpen = ref(!!query.value)
const { data, error, loading, refresh } = useMonitorPoll(nodes.list, '服务器状态读取失败')
const connected = computed(() => (data.value?.nodes || []).filter(n => n.state === 'online').map(n => n.id))
const snapshots = useMonitorPoll(async signal => {
  const entries = await Promise.all(['', ...connected.value].map(async (id): Promise<[string, Inventory]> => {
    try {
      const report = await nodeRequest<Inventory>(id, '/server/inventory', { signal })
      return [id, report]
    } catch (e) {
      return [id, { items: [], warnings: [errorText(e, '资源清单读取失败')], today: null }]
    }
  }))
  return new Map(entries)
}, '读取资源清单失败', 30000)
watch(() => connected.value.join(), snapshots.refresh)
function reload() { refresh(); snapshots.refresh() }
const servers = computed(() => {
  if (!data.value) return []
  const local = { ...data.value.local, id: '', name: '主面板', state: 'online', group: '', tags: '', address: '' }
  const agents = data.value.nodes.filter(n => ['online','offline'].includes(n.state))
  return [local, ...agents].map(node => {
    const online = node.state === 'online'
    const report = online ? snapshots.data.value?.get(node.id) : undefined
    const alerts = snapshots.data.value?.get('')?.remote_alerts?.[node.id]
    const items: Resource[] = online ? withHubAlerts(report?.items || [], alerts) : [{ kind: 'node', id: node.id, name: node.name, state: '已离线', problem: true }]
    return { ...node, online, report, items, issues: items.filter(s => s.problem).length }
  })
})
const rows = computed(() => servers.value.flatMap(host => host.items.map(item => ({
  host, item, related: linkedResource(host.items, item), transfer: transferURL(host.id, item),
}))))
const metrics = computed(() => {
  const all = rows.value
  const count = (kind: Resource['kind']) => all.filter(r => r.item.kind === kind).length
  const online = servers.value.filter(s => s.online).length
  const offline = servers.value.length - online
  const issues = all.filter(r => r.item.problem).length
  const today = servers.value.reduce((n, s) => n + (s.report?.today || 0), 0)
  const ready = servers.value.some(s => s.report?.today != null)
  return [
    { label: '在线服务器', value: online + ' / ' + servers.value.length, detail: offline + ' 台离线', danger: !!offline },
    { label: '静态网站', value: ready ? count('site') : '—', detail: count('domain') + ' 个域名' },
    { label: '容器', value: ready ? count('container') : '—', detail: count('project') + ' 个编排项目' },
    { label: '托管程序', value: ready ? count('program') : '—', detail: all.filter(r => r.item.kind === 'program' && r.item.state === '运行中').length + ' 个运行中' },
    { label: '今日流量', value: ready ? formatBytes(today) : '—', detail: '上传和下载总量' },
    { label: '异常项', value: issues, danger: issues > 0, detail: servers.value.filter(s => s.issues).length + ' 台需关注' },
  ]
})
const filters = { all: '全部资源', issue: '所有异常', site: '网站', domain: '域名与证书', project: '编排项目', container: '容器', program: '托管程序', database: '数据库', service: '异常服务' }
const shown = computed(() => {
  const match = query.value.trim().toLowerCase()
  return rows.value.filter(({ host, item, related }) =>
    (server.value === '*' || host.id === server.value) &&
    (filter.value === 'all' || filter.value === item.kind || (filter.value === 'issue' && item.problem)) &&
    (!match || [host.name, host.hostname, host.address, host.group, host.tags, item.name, item.state, item.detail,
      related?.name, ...item.domains || []].join(' ').toLowerCase().includes(match)),
  )
})
const limit = ref(100)
watch([query, filter, server], () => { limit.value = 100 })
watch(() => route.query.q, q => {
  query.value = String(q || '')
  focusItems('*', 'all', false)
})
function focusItems(id: string, kind = 'issue', clear = true) {
  board.value = false
  if (clear) query.value = ''
  server.value = id
  filter.value = kind
  inventoryOpen.value = true
}
const partial = computed(() => servers.value.filter(s => s.online && s.report?.warnings.length))
</script>

<template>
  <div class="page fleet" :class="{ board }" @keydown.esc="board = false">
    <PageHeader title="全局总览" description="包含主面板。资源与流量汇总来自已返回数据的在线服务器。">
      <div v-if="!board" class="segments">
        <button :aria-pressed="!inventoryOpen" @click="inventoryOpen = false">服务器状态</button>
        <button :aria-pressed="inventoryOpen" @click="inventoryOpen = true">资源清单</button>
      </div>
      <router-link v-if="!readOnly && !board" to="/fleet/operations" class="link">批量运维<AppIcon name="arrow"/></router-link>
      <el-button :loading="loading || snapshots.loading.value" @click="reload"><AppIcon v-if="!loading && !snapshots.loading.value" name="refresh"/>刷新</el-button>
      <el-button type="primary" @click="board = !board"><AppIcon name="monitor"/>{{ board ? '退出大屏' : '监控大屏' }}</el-button>
    </PageHeader>
    <p v-if="error && (data || (inventoryOpen && !board))" class="banner bad">{{ error }}</p>
    <MetricStrip v-if="data && (!inventoryOpen || board)" :items="metrics"/>
    <div v-if="partial.length" class="banner warn">
      <AppIcon name="alert"/>
      <details class="txt">
        <summary>{{ partial.length }} 台服务器的资源清单不完整</summary>
        <p v-for="s in partial" :key="s.id">{{ s.name }} · {{ s.report?.warnings.join('，') }}</p>
      </details>
    </div>
    <section v-show="!inventoryOpen || board" class="panel list-panel">
      <div class="panel-h"><h2>服务器状态</h2><button class="link" @click="focusItems('*')">查看所有异常<AppIcon name="arrow"/></button></div>
      <ListState :loading="loading && !data" :error="!data ? error : ''" @retry="reload">
        <div class="host-list">
          <article v-for="s in servers" :key="s.id">
            <div class="identity">
              <div>
                <a v-if="s.online" :href="serverURL(s.id)" class="link"><strong>{{ s.name }}</strong></a>
                <strong v-else>{{ s.name }}</strong>
                <span class="sub">{{ [s.group, s.address || s.hostname].filter(Boolean).join(' · ') }}</span>
              </div>
              <span class="pill" :class="s.online ? 'ok' : 'bad'">{{ s.online ? '在线' : '离线' }}</span>
            </div>
            <NodeUsage v-if="s.online" :summary="s.summary"/>
            <span v-else class="muted">暂无实时数据</span>
            <div class="today"><span class="muted">今日流量</span><b>{{ s.report?.today != null ? formatBytes(s.report.today) : '—' }}</b></div>
            <div class="links">
              <button v-if="s.issues" class="link danger" @click="focusItems(s.id)">{{ s.issues }} 项异常</button>
              <span v-else-if="!s.report" class="muted">读取中…</span>
              <span v-else-if="s.report.warnings.length" class="muted">清单不完整</span>
              <span v-else class="muted">暂无异常</span>
              <button v-if="s.online" class="link" @click="focusItems(s.id, 'all')">查看资源<AppIcon name="arrow"/></button>
            </div>
          </article>
        </div>
      </ListState>
    </section>
    <section v-show="inventoryOpen && !board" class="panel resources list-panel">
      <div class="panel-h">
        <h2>资源清单 <span class="tag">{{ shown.length }}</span></h2>
        <div class="actions">
          <el-select v-model="server" filterable aria-label="选择服务器" :empty-values="[null, undefined]">
            <el-option label="全部服务器" value="*"/><el-option v-for="s in servers" :key="s.id" :value="s.id" :label="s.name"/>
          </el-select>
          <el-select v-model="filter" aria-label="资源类型"><el-option v-for="(name,key) in filters" :key="key" :label="name" :value="key"/></el-select>
          <FilterField v-model="query" placeholder="域名、应用、服务器或标签"/>
        </div>
      </div>
      <ListState :loading="snapshots.loading.value && !snapshots.data.value" :error="snapshots.error.value"
        :empty="!shown.length" title="未找到匹配的资源" icon="search" @retry="snapshots.refresh">
        <div class="tbl-wrap"><table class="rtable">
          <thead><tr><th>资源</th><th>类型</th><th>服务器</th><th>状态与到期时间</th><th>操作</th></tr></thead>
          <tbody><tr v-for="{ host, item, related, transfer } in shown.slice(0,limit)" :key="[host.id,item.kind,item.id,item.name].join(':')">
            <td>
              <strong>{{ item.name }}</strong><span v-if="item.detail || item.domains?.length" class="sub">{{ item.detail || item.domains?.join('、') }}</span>
              <span v-if="related" class="sub">{{ resourceKinds[related.kind] }} · {{ related.name }}</span>
            </td>
            <td data-label="类型">{{ resourceKinds[item.kind] }}</td>
            <td data-label="服务器"><a v-if="host.online" class="link" :href="serverURL(host.id)">{{ host.name }}</a><span v-else>{{ host.name }}</span></td>
            <td data-label="状态"><div><span :class="{ danger: item.problem }">{{ item.state }}</span><span v-if="item.expires_at" class="sub">{{ formatTime(item.expires_at) }} 到期</span></div></td>
            <td>
              <div class="row-act">
                <template v-if="!readOnly">
                  <a v-if="related" :href="serverURL(host.id, resourcePath(related))" class="link">进入应用</a>
                  <a :href="item.kind === 'node' ? '/nodes' : serverURL(item.hub ? '' : host.id, resourcePath(item))" class="link">{{ item.kind === 'container' ? '日志' : '管理' }}</a>
                  <a v-if="item.kind === 'container' && item.state === '运行中'" class="link" :href="serverURL(host.id, '/terminal?container=' + encodeURIComponent(item.id) + '&name=' + encodeURIComponent(item.name))">终端</a>
                  <a v-if="transfer" :href="transfer" class="link">迁移</a>
                </template>
                <a v-if="item.kind === 'domain'" class="link" :href="serverURL(host.id, '/statistics?host=' + encodeURIComponent(item.name))">统计</a>
                <a v-else-if="readOnly && host.online" class="link" :href="serverURL(host.id)">查看服务器</a>
                <span v-else-if="readOnly">—</span>
              </div>
            </td>
          </tr></tbody>
        </table></div>
        <button v-if="shown.length > limit" class="link more" @click="limit += 100">加载更多</button>
      </ListState>
    </section>
  </div>
</template>

<style scoped>
.fleet.board { position: fixed; inset: 0; z-index: 2100; overflow: hidden; padding: var(--pad); background: var(--canvas); align-content: start; }
.banner summary { cursor: pointer; }
.banner details p { margin-top: 6px; overflow-wrap: anywhere; }
.list-panel > .host-list { flex: 1; min-height: 100px; overflow: auto; }
.host-list article { display: grid; align-items: center; gap: var(--gap); padding: 15px var(--pad); grid-template-columns: minmax(150px,.85fr) minmax(260px,1.6fr) .5fr auto; }
.host-list article + article { border-top: 1px solid var(--line); }
.identity, .links, .today { display: flex; align-items: center; justify-content: space-between; gap: 10px; font-size: 13px; }
.identity { min-width: 0; }
.identity div, td:first-child { overflow-wrap: anywhere; }
.identity strong { font-size: 15px; }
.today { display: grid; gap: 4px; }
.today b { font-variant-numeric: tabular-nums; }
.links { min-width: 155px; }
.resources { scroll-margin: 16px; }
.resources .el-select { width: 138px; }
.board .host-list { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,345px),1fr)); gap: 1px; align-content: start; background: var(--line); }
.board .host-list article { grid-template-columns: 1fr auto; align-content: start; background: var(--surface); border: 0; }
.board .identity, .board .usage { grid-column: 1/-1; }
.more { margin: 15px auto; display: block; }
@media(min-width:981px) { th:first-child { width: 32%; } th:last-child { width: 200px; } }
@media(max-width:1100px) {
  .host-list article { grid-template-columns: 1fr auto; gap: 13px; }
  .identity, .usage { grid-column: 1/-1; }
  .today { display: flex; justify-content: start; flex-wrap: wrap; }
}
@media(max-width:600px) {
  .resources .actions { width: 100%; }
  .resources .el-select { flex: 1; min-width: 110px; }
  .links { min-width: 0; flex-wrap: wrap; }
  .today { display: grid; }
}
</style>
