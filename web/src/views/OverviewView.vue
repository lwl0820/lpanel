<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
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
  <div v-if="readOnly" class="page home">
    <PageHeader title="概览"><router-link to="/fleet" class="link">查看全部节点<AppIcon name="arrow"/></router-link></PageHeader>
    <MonitorSummary :data="summary" :error="summaryError"/>
    <MonitorHistory/>
    <MonitorDisks/>
  </div>
  <div v-else class="page home">
    <PageHeader title="概览">
      <span v-if="summary && !summaryError" class="sample-time">采样于 {{ formatSampleTime(summary.at) }}</span>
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
    </PageHeader>
    <ToolInstallNotice v-if="summary && !summary.cpu_model" feature="overview"/>
    <MonitorSummary :data="summary" :error="summaryError"/>
    <OperationBanner :operation="operation" :label="operationLabel" @close="operation = null"/>
    <div class="dashboard">
      <div class="page dashboard-column">
        <MonitorHistory/>
        <ListState :loading="loading" :error="loadError" @retry="reload">
          <div v-if="data" class="page">
            <section class="panel services">
              <h2>托管资源</h2>
              <div>
                <router-link v-for="s in stats" :key="s.to" :to="s.to">
                  <span class="service-label"><AppIcon :name="s.icon"/>{{ s.label }}<AppIcon name="chevron"/></span>
                  <strong>{{ s.value }}</strong><span class="muted">{{ s.hint }}</span>
                </router-link>
              </div>
            </section>
            <section class="panel tasks">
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
          </div>
        </ListState>
      </div>
      <div class="page dashboard-column">
        <MonitorDisks/>
        <section v-if="data" class="panel access">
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
        <HostInfo :data="summaryError ? undefined : summary">
          <router-link v-if="data" class="text-link" to="/settings?tab=upgrade">LPanel {{ data.upgrade.current }} <AppIcon name="chevron"/></router-link>
        </HostInfo>
      </div>
    </div>
    <RequestCertificateDialog v-model:open="certificateDialog" :binding="certificateBinding" @done="certificateDone"/>
  </div>
</template>

<style scoped>
.dashboard { display: grid; grid-template-columns: minmax(0,1fr); gap: var(--gap); }
.dashboard, .dashboard-column { grid-auto-rows: max-content; align-content: start; }
@media(max-width:820px) {
  .dashboard-column { display: contents; }
  .dashboard :deep(.history) { order: -2; }
  .dashboard :deep(.host-info) { order: -1; }
}
@media(min-width:821px) {
  .dashboard { min-height: 0; overflow: auto; }
  .home :deep(.metrics) { flex: none; }
}
@media(min-width:1051px) {
  .dashboard { grid-template-columns: minmax(0,1.75fr) minmax(300px,1fr); }
  .dashboard:not(:has(.expanded)) { grid-template-rows: minmax(0,1fr); }
  .dashboard-column { min-height: 0; overflow: auto; }
  .dashboard-column:has(.expanded) { display: contents; }
  .dashboard :deep(.expanded) { grid-column: 1/-1; }
}
.services { padding: 18px 0 22px; }
.services h2 { margin: 0 var(--pad) 18px; }
.services > div { display: grid; grid-template-columns: repeat(3,1fr); }
.services a { padding-inline: var(--pad); display: grid; gap: 4px; font-size: 13px; }
.services a + a { border-left: 1px solid var(--line); }
.service-label { color: var(--text); font-size: 14px; display: flex; align-items: center; gap: 8px; }
.service-label .icon:first-child { color: var(--accent); }
.service-label .icon:last-child { margin-left: auto; color: var(--muted); width: 14px; }
.services strong { font-size: 26px; }
.services a:hover :is(strong,.service-label) { color: var(--accent); }
.task, .all-clear { display: flex; align-items: center; gap: 12px; padding: 14px var(--pad); }
.task + .task { border-top: 1px solid var(--line); }
.task > div { flex: 1; overflow-wrap: anywhere; }
.all-clear { color: var(--muted); padding-block: 24px; }
.all-clear .icon { color: var(--accent); }
.access dl { display: grid; grid-template-columns: auto minmax(0,1fr); align-items: baseline; gap: 14px; }
dt { color: var(--muted); font-size: 13px; }

@media(max-width:650px) {
  .home .sample-time { display: none; }
  .services > div { grid-template-columns: 1fr; }
  .services a { grid-template-columns: 1fr auto; align-items: center; padding-block: 10px; }
  .services a + a { border-left: none; border-top: 1px solid var(--line); }
  .services strong { grid-area: 1 / 2 / 3; font-size: 20px; }
  .service-label .icon:last-child { display: none; }
  .services { padding-bottom: 8px; }
  .services h2 { margin-bottom: 8px; }
}
</style>
