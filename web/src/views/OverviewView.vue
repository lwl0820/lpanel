<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { layout } from '../theme'
import { pages } from '../navigation'
import { activeNode, currentHost } from '../nodes-api'
import { readOnly } from '../api'
import { ElButton, ElDropdown, ElDropdownItem, ElDropdownMenu } from 'element-plus'
import { projects, type Project } from '../projects-api'
import { sites, type Site } from '../sites-api'
import { bindingMessages, domains, panelLoginURL, type Access, type Binding } from '../domain-api'
import { upgrades, type UpgradeState } from '../upgrade-api'
import { overviewTodos } from '../cert'
import { useOperation } from '../useOperation'
import { errorText, formatDate, formatSampleTime, formatTime } from '../format'
import AppIcon from '../components/AppIcon.vue'
import PageHeader from '../components/PageHeader.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'
import ListState from '../components/ListState.vue'
import MonitorSummary from '../components/MonitorSummary.vue'
import OperationBanner from '../components/OperationBanner.vue'
import CertificateError from '../components/CertificateError.vue'
import RequestCertificateDialog, { type CertificateRequestResult } from '../components/RequestCertificateDialog.vue'
import { useMonitorPoll } from '../useMonitorPoll'
import { serverMonitor } from '../server-monitor-api'
import MonitorHistory from '../components/MonitorHistory.vue'
import MonitorDisks from '../components/MonitorDisks.vue'
import HostInfo from '../components/HostInfo.vue'

const detail = ref('主机信息')
const mobileTab = ref(!readOnly.value && layout.value === 'tasks' ? '待处理' : '资源趋势')
const shortcuts = ['/programs','/server/files','/backups','/domains','/logs','/tasks'].map(path => pages.find(p => p.to === path)!)
const { data: summary, error: summaryError } = useMonitorPoll(serverMonitor.summary, '暂时无法读取主机用量')
interface Data { projects: Project[]; sites: Site[]; bindings: Binding[]; access: Access; upgrade: UpgradeState }
const data = ref<Data | null>(null)
const loading = ref(true)
const loadError = ref('')
const now = ref(new Date())
const { operation, label: operationLabel, busy, track } = useOperation(domains.operation)
// 任一接口失败都整块显示错误，不用 0 冒充真实数据
async function load() {
  loadError.value = ''
  try {
    const [p, s, b, access, upgrade] = await Promise.all([projects.list(), sites.list(), domains.list(), domains.access(), upgrades.status()])
    data.value = { projects: p, sites: s, bindings: b, access, upgrade }; now.value = new Date()
  } catch (e) { data.value = null; loadError.value = errorText(e, '读取概览失败') } finally { loading.value = false }
}
onMounted(() => { if (!readOnly.value) void load() })
async function reload() { loading.value = true; await load() }
const bound = (kind: Binding['kind'], id: string) => data.value?.bindings.some(b => b.kind === kind && b.resource_id === id)
const todos = computed(() => data.value ? overviewTodos(data.value.bindings, data.value.upgrade, now.value) : [])
const stats = computed(() => {
  const d = data.value
  if (!d) return []
  return [
    { to: '/projects', icon: 'projects', label: '编排项目', value: d.projects.length, hint: d.projects.filter(p => bound('project', p.id)).length + ' 个已绑定域名' },
    { to: '/sites', icon: 'sites', label: '静态网站', value: d.sites.length, hint: d.sites.filter(s => s.spa).length + ' 个单页应用' },
    { to: '/domains', icon: 'domains', label: '域名', value: d.bindings.length, hint: d.bindings.filter(b => b.certificate_status === 'enabled').length + ' 个已启用 HTTPS' },
  ] as const
})
const url = computed(() => data.value ? panelLoginURL(data.value.access) : '')
const certificateDialog = ref(false)
const certificateBinding = ref<Binding | null>(null)
function certificate(b: Binding) {
  certificateBinding.value = b
  certificateDialog.value = true
}
async function certificateDone({ binding, operation }: CertificateRequestResult) {
  const result = await track(operation, ...bindingMessages(operation, binding.domain), binding.kind === 'panel' ? '访问入口可能已变更，请到“域名与证书”确认结果。' : undefined)
  if (result) await load()
}
</script>

<template>
  <div class="page home">
    <PageHeader :title="layout === 'tasks' ? '今日巡检' : layout === 'tree' ? activeNode?.name || currentHost() || '单机概览' : '单机概览'">
      <router-link v-if="readOnly" class="link" to="/fleet">查看全部节点<AppIcon name="arrow"/></router-link>
      <template v-else>
        <span v-if="summary && !summaryError" class="sample-time">采样于 {{ formatSampleTime(summary.at) }}</span>
        <router-link class="link" to="/terminal"><AppIcon name="terminal"/>终端</router-link>
        <router-link class="link" to="/server/processes">实时进程<AppIcon name="arrow"/></router-link>
        <el-button title="刷新托管资源和待办" aria-label="刷新托管资源和待办" :loading="loading" @click="reload"><AppIcon v-if="!loading" name="refresh"/></el-button>
        <el-dropdown trigger="click" placement="bottom-end" @command="$router.push($event)">
          <el-button type="primary"><AppIcon name="plus"/>新建<AppIcon name="down"/></el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="/projects?new=1"><AppIcon name="projects"/>编排项目</el-dropdown-item>
              <el-dropdown-item command="/sites?new=1"><AppIcon name="sites"/>静态网站</el-dropdown-item>
              <el-dropdown-item command="/domains?new=1"><AppIcon name="domains"/>绑定域名</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </template>
    </PageHeader>
    <ToolInstallNotice v-if="!readOnly && summary && !summary.cpu_model" feature="overview"/>
    <OperationBanner :operation="operation" :label="operationLabel" @close="operation = null"/>
    <div class="segments mobile-tabs">
      <button v-for="name in readOnly ? ['资源趋势','主机信息'] : ['资源趋势','待处理','托管资源','主机信息']" :key="name" :aria-pressed="mobileTab === name" @click="mobileTab = name">{{ name }}</button>
    </div>
    <div class="dashboard" :class="{ viewer: readOnly }" :data-tab="mobileTab">
      <div class="summary"><MonitorSummary :data="summary" :error="summaryError"/></div>
      <MonitorHistory/>
      <ListState v-if="!readOnly" :loading="loading" :error="loadError" @retry="reload">
        <template v-if="data">
          <section class="panel services">
            <div class="panel-h"><h2>托管资源</h2><router-link to="/programs" class="link">程序管理<AppIcon name="chevron"/></router-link></div>
            <div>
              <router-link v-for="s in stats" :key="s.to" :to="s.to">
                <span class="service-label"><AppIcon :name="s.icon"/>{{ s.label }}<AppIcon name="chevron"/></span>
                <strong>{{ s.value }}</strong><span class="muted">{{ s.hint }}</span>
              </router-link>
            </div>
          </section>
          <section class="panel todos">
            <div class="panel-h">
              <h2>待处理 <span class="tag" :class="{ warn: todos.length }">{{ todos.length }}</span></h2>
              <router-link to="/domains" class="link">域名与证书<AppIcon name="chevron"/></router-link>
            </div>
            <p v-if="!todos.length" class="all-clear"><AppIcon name="check"/>暂无待处理的证书或升级</p>
            <div v-for="t in todos" :key="t.kind === 'upgrade' ? t.kind : t.binding.id" class="task">
              <template v-if="t.kind === 'cert-failed'">
                <AppIcon name="alert" class="danger"/>
                <div>
                  <b>{{ t.binding.domain }} 未能启用 HTTPS</b>
                  <CertificateError class="sub" :message="t.binding.certificate_error || '请检查域名解析和 80 端口后重试。'"/>
                </div>
                <el-button size="small" :disabled="busy" @click="certificate(t.binding)">重试</el-button>
              </template>
              <template v-else-if="t.kind === 'cert-expiring'">
                <AppIcon name="clock" :class="{ danger: t.days < 0 }"/>
                <div><b>{{ t.binding.domain }} 证书{{ t.days < 0 ? '已过期' : t.days ? t.days + ' 天后到期' : '将在 24 小时内到期' }}</b><p class="sub">到期日 {{ formatDate(t.binding.expires_at) }}</p></div>
                <el-button size="small" :disabled="busy" @click="certificate(t.binding)">续期</el-button>
              </template>
              <template v-else>
                <AppIcon name="up"/>
                <div><b>可升级到 {{ data.upgrade.latest }}</b><p class="sub">当前 {{ data.upgrade.current }}<template v-if="data.upgrade.checked_at"> · 检查于 {{ formatTime(data.upgrade.checked_at) }}</template></p></div>
                <el-button size="small" @click="$router.push('/settings?tab=upgrade')">查看</el-button>
              </template>
            </div>
          </section>
        </template>
      </ListState>
      <section v-if="!readOnly && (layout === 'tasks' || layout === 'top')" class="panel shortcuts">
        <h2>常用操作</h2>
        <nav>
          <router-link v-for="item in shortcuts" :key="item.to" :to="item.to">
            <AppIcon :name="item.icon"/>{{ item.label }}<AppIcon name="chevron"/>
          </router-link>
        </nav>
      </section>
      <section class="panel details">
        <div class="segments">
          <button v-for="name in readOnly ? ['主机信息','磁盘空间'] : ['主机信息','磁盘空间','面板访问']" :key="name" :aria-pressed="detail === name" @click="detail = name">{{ name }}</button>
        </div>
        <HostInfo v-if="detail === '主机信息'" :data="summaryError ? undefined : summary">
          <router-link v-if="data" class="text-link" to="/settings?tab=upgrade">LPanel {{ data.upgrade.current }} <AppIcon name="chevron"/></router-link>
        </HostInfo>
        <MonitorDisks v-else-if="detail === '磁盘空间'"/>
        <section v-else-if="data" class="panel access">
          <div class="panel-h">
            <h2>面板访问</h2>
            <router-link to="/settings" class="link">设置<AppIcon name="chevron"/></router-link>
          </div>
          <dl class="panel-b">
            <dt>登录地址</dt><dd class="mono">{{ url }}</dd>
            <dt>HTTPS</dt><dd><span :class="['pill',data.access.https ? 'ok' : 'idle']">{{ data.access.https ? '已启用' : '未启用' }}</span></dd>
            <dt>证书账户</dt><dd><router-link to="/domains/acme-accounts" class="link">管理 ACME 账户<AppIcon name="chevron"/></router-link></dd>
          </dl>
        </section>
        <p v-else class="panel-b muted">{{ loadError || '正在读取面板访问设置…' }}</p>
      </section>
    </div>
    <RequestCertificateDialog v-model:open="certificateDialog" :binding="certificateBinding" @done="certificateDone"/>
  </div>
</template>

<style scoped>
.home { container-type: size; }
.mobile-tabs { display: none; }
.dashboard {
  flex: 1; min-height: 0; display: grid; gap: var(--gap);
  grid-template: 'summary summary' auto 'history details' minmax(0,1fr) 'services todos' minmax(0,.62fr) / minmax(0,2fr) minmax(310px,1fr);
}
.dashboard > * { min-height: 0; min-width: 0; overflow: auto; }
.summary { grid-area: summary; }
.summary :deep(.metrics) { height: 100%; }
.dashboard :deep(.history) { grid-area: history; }
.details { grid-area: details; display: flex; flex-direction: column; }
.details .segments { flex: none; margin: 10px auto 0; }
.details > :deep(.panel) { border: 0; box-shadow: none; overflow: auto; flex: 1; }
.details :deep(.host-id) { padding-block: 10px; }
.details :deep(.host-body) { padding-block: 10px; gap: 8px; }
.details :deep(.host-info) { display: block; }
.todos { grid-area: todos; }
.services { grid-area: services; display: flex; flex-direction: column; }
.services > div:last-child { display: grid; grid-template-columns: repeat(3,1fr); align-items: center; flex: 1; padding-block: 8px; }
.shortcuts { grid-area: shortcuts; padding: 12px var(--pad); }
.shortcuts nav { display: flex; flex-wrap: wrap; margin-top: 10px; gap: 8px; }
.shortcuts a { flex: 1; padding: 7px; border: 1px solid var(--line); border-radius: 7px; white-space: nowrap; display: flex; align-items: center; justify-content: center; gap: 6px; color: var(--text); }
.shortcuts a:hover { background: var(--tint); color: var(--accent); }
.shortcuts a .icon:first-child { color: var(--accent); }
.shortcuts a .icon:last-child { display: none; margin-left: auto; }
.dashboard > :deep(.state) { grid-area: services; min-height: 0; padding: 10px; }
@container (width >= 810px) and (height > 550px) {
  [data-layout=top] .dashboard {
    grid-template: 'summary summary' auto 'history todos' minmax(0,1fr) 'history services' minmax(0,1fr) 'history details' minmax(0,.65fr) 'shortcuts details' minmax(0,.7fr) / minmax(0,2.8fr) minmax(320px,1fr);
  }
  [data-layout=top] .services > div:last-child { grid-template-columns: 1fr; }
  [data-layout=top] .services > div:last-child a { display: flex; align-items: center; justify-content: space-between; border: 0; }
  [data-layout=top] .services strong { font-size: 18px; }
  [data-layout=top] .services .muted { display: none; }
  [data-layout=tree] .dashboard {
    grid-template: 'history summary' minmax(0,1.55fr) 'services todos' minmax(0,1fr) 'details details' minmax(0,.8fr) / minmax(0,1.5fr) minmax(320px,1fr);
  }
  [data-layout=tree] .dashboard:not(.viewer) .summary :deep(.metrics) { grid-template-columns: 1fr 1fr; height: 100%; }
  [data-layout=tree] .summary :deep(.metric) { padding: 10px; }
  [data-layout=tree] .summary :deep(.spark) { width: 28%; }
  [data-layout=tree] .details { flex-direction: row; }
  [data-layout=tree] .details .segments { flex-direction: column; align-self: start; margin: 8px; }
  [data-layout=tree] .details :deep(.host-info) { display: flex; }
  [data-layout=tree] .details :deep(.host-id) { border: 0; flex: 0 0 32%; }
  [data-layout=tree] .details :deep(.host-body) { flex-direction: row; align-items: center; gap: 24px; }
  [data-layout=tree] .details :deep(.host-body > div:last-child) { flex: 1; min-width: 165px; }
  [data-layout=tasks] .dashboard {
    grid-template: 'todos summary' auto 'shortcuts history' minmax(0,1fr) 'details services' minmax(0,.55fr) / minmax(310px,1fr) minmax(0,2.4fr);
  }
  [data-layout=tasks] .todos { max-height: 20vh; }
  [data-layout=tasks] .task { padding-block: 6px; }
  [data-layout=tasks] .shortcuts { display: flex; flex-direction: column; }
  [data-layout=tasks] .shortcuts nav { flex: 1; flex-direction: column; flex-wrap: nowrap; gap: 0; }
  [data-layout=tasks] .shortcuts a { justify-content: start; padding: 5px 10px; border-width: 0 0 1px; border-radius: 0; }
  [data-layout=tasks] .shortcuts a .icon:last-child { display: block; }
  [data-layout] .dashboard.viewer { grid-template: 'summary summary' auto 'history details' minmax(0,1fr) / minmax(0,2fr) minmax(310px,1fr); }
  [data-layout] .dashboard:has(.expanded) { grid-template: 'history' minmax(0,1fr) / 1fr; }
  .dashboard:has(.expanded) > :not(.history) { display: none; }
}
@container (width < 810px) or (height <= 550px) {
  .mobile-tabs { display: flex; flex: none; flex-wrap: nowrap; overflow: auto; }
  .mobile-tabs button { flex: 1; white-space: nowrap; padding: 6px; }
  .dashboard { display: flex; flex-direction: column; }
  .dashboard > * { flex: 1; }
  .dashboard .summary { flex: none; max-height: 42%; }
  .summary :deep(.metrics) { height: auto; }
  .dashboard .shortcuts, .dashboard[data-tab="资源趋势"] > :not(.summary,.history),
  .dashboard[data-tab="待处理"] > :not(.todos,.state), .dashboard[data-tab="托管资源"] > :not(.services,.state),
  .dashboard[data-tab="主机信息"] > :not(.details), .dashboard:has(.expanded) > .summary { display: none; }
}
@container ((width >= 810px) and (height <= 550px)) or ((width >= 560px) and (height <= 405px)) {
  .dashboard { flex-direction: row-reverse; }
  .dashboard .summary { flex: 0 0 max(34%,252px); max-height: none; }
  .summary :deep(.metrics) { grid-template-columns: repeat(2,minmax(0,1fr)); min-height: 100%; }
  .summary :deep(.metric) { padding: 8px 10px; }
  .summary :deep(.spark), .summary :deep(.track) { width: 25%; }
  .summary :deep(.gauge) { display: none; }
}
@container (height <= 405px) {
  .summary :deep(.reading p) { display: none; }
  .summary :deep(.metric) { padding-block: 4px; }
  .summary :deep(.metric strong) { font-size: 19px; margin-block: 2px; }
}
.services > div:last-child a { padding-inline: var(--pad); display: grid; gap: 4px; font-size: 13px; }
.services > div:last-child a + a { border-left: 1px solid var(--line); }
.service-label { color: var(--text); font-size: 14px; display: flex; align-items: center; gap: 8px; }
.service-label .icon:first-child { color: var(--accent); }
.service-label .icon:last-child { margin-left: auto; color: var(--muted); width: 14px; }
.services strong { font-size: 26px; }
.services > div:last-child a:hover :is(strong,.service-label) { color: var(--accent); }
.task, .all-clear { display: flex; align-items: center; gap: 10px; padding: 9px var(--pad); }
.task + .task { border-top: 1px solid var(--line); }
.task > div { flex: 1; overflow-wrap: anywhere; }
.all-clear { color: var(--muted); padding-block: 24px; }
.all-clear .icon { color: var(--accent); }
.access dl { display: grid; grid-template-columns: auto minmax(0,1fr); align-items: baseline; gap: 14px; }
dt { color: var(--muted); font-size: 13px; }

@media(min-width:1001px) {
  .dashboard .panel-h { padding-block: 10px; }
  .dashboard .task .sub { margin-top: 0; font-size: 12px; }
  .dashboard .task b { font-size: 13px; }
  [data-layout=tasks] .details :deep(.host-id), [data-layout=top] .details :deep(.host-id) { display: flex; padding-block: 6px; }
  .dashboard .services > div:last-child a { padding-inline: 14px; }
  [data-layout=top] .services > div:last-child a + a { border: 0; }
}
@media(max-height:800px) and (min-width:1001px) {
  .dashboard .panel-h { padding-block: 7px; }
  .dashboard .task { padding-block: 6px; }
  .dashboard .services strong { font-size: 20px; }
  [data-layout=top] .todos .task { padding-block: 5px; }
  [data-layout=top] .todos .task p.sub { display: none; }
  [data-layout=top] .dashboard .services strong { font-size: 15px; }
  .dashboard .task .sub:not(.danger) { font-size: 11px; }
  [data-layout=tasks] .task p.sub { display: none; }
  .details :deep(.host-id),.details :deep(.host-body) { padding-block: 6px; }
  .details :deep(.host-body) { gap: 4px; }
  .details :deep(.host-id > div) { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
  .details :deep(.host-id h2) { font-size: 15px; }
  .details :deep(.host-body > div:first-child) { display: flex; align-items: baseline; gap: 8px; }
}
@media(max-width:650px) {
  .home .sample-time { display: none; }
  .home :deep(.page-head .actions) { width: 100%; justify-content: space-between; }
  .home :deep(.page-head .actions .link) { font-size: 13px; }
  .services > div:last-child { grid-template-columns: 1fr; align-content: start; }
  .services > div:last-child a { grid-template-columns: 1fr auto; align-items: center; padding-block: 10px; }
  .services > div:last-child a + a { border-left: none; border-top: 1px solid var(--line); }
  .services strong { grid-area: 1 / 2 / 3; font-size: 20px; }
  .service-label .icon:last-child { display: none; }
  .services { padding-bottom: 8px; }
}
</style>
