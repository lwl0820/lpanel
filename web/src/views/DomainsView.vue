<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElButton, ElMessage, ElMessageBox } from 'element-plus'
import { useRoute, useRouter } from 'vue-router'
import type { Operation } from '../api'
import { acme, type ACMEAccount } from '../acme-api'
import { bindingMessages, domains, isIPAddress, isWildcardHostname, type Binding } from '../domain-api'
import { projects, type Project } from '../projects-api'
import { programs, type Program } from '../programs-api'
import { sites, type Site } from '../sites-api'
import { certificateActionLabel, certState, daysLeft } from '../cert'
import { useOperation } from '../useOperation'
import { errorText, formatDate } from '../format'
import AppIcon from '../components/AppIcon.vue'
import FilterField from '../components/FilterField.vue'
import PageHeader from '../components/PageHeader.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'
import ListState from '../components/ListState.vue'
import CertPill from '../components/CertPill.vue'
import CertificateError from '../components/CertificateError.vue'
import RowMenu, { type MenuItem } from '../components/RowMenu.vue'
import OperationBanner from '../components/OperationBanner.vue'
import BindDomainDialog, { type BindResult } from '../components/BindDomainDialog.vue'
import RequestCertificateDialog, { type CertificateRequestResult } from '../components/RequestCertificateDialog.vue'
const items = ref<Binding[]>([])
const projectList = ref<Project[]>([])
const programList = ref<Program[]>([])
const siteList = ref<Site[]>([])
const accounts = ref<ACMEAccount[]>([])
const accountsById = computed(() => new Map(accounts.value.map(account => [account.id, account])))
const loading = ref(true)
const loadError = ref('')
const now = ref(new Date())
const { operation, label: operationLabel, busy, track } = useOperation(domains.operation)
// 面板域名变更后显示新地址，证书生效后旧入口可能不可用
const accessURL = ref('')
async function load() {
  loadError.value = ''
  try {
    const [bindings, projectData, siteData, accountData, programData] = await Promise.all([domains.list(), projects.list(), sites.list(), acme.list(), programs.list()])
    items.value = bindings
    projectList.value = projectData
    siteList.value = siteData
    programList.value = programData.programs
    accounts.value = accountData.accounts
    now.value = new Date()
  } catch (e) { loadError.value = errorText(e, '读取域名失败') } finally { loading.value = false }
}
const route = useRoute()
const router = useRouter()
onMounted(async () => {
  await load()
  if (route.query.new === '1' && !loadError.value) {
    edit()
    void router.replace('/domains')
  }
})
async function reload() { loading.value = true; await load() }
const KIND = { panel: '面板', project: '编排项目', site: '静态网站', program: '程序' }
function target(b: Binding) {
  if (b.kind === 'panel') return { name: '本面板', detail: '' }
  if (b.kind === 'program') return {
    name: programList.value.find(p => p.id === b.resource_id)?.name ?? '已删除的程序',
    detail: b.upstream,
  }
  if (b.kind === 'project') return {
    name: projectList.value.find(p => p.id === b.resource_id)?.name ?? '已删除的项目',
    detail: b.host_port
      ? b.service ? `宿主机监听 ${b.service} · ${b.upstream}` : `自定义端口 ${b.host_port}`
      : `${b.service}:${b.container_port}`,
  }
  const site = siteList.value.find(s => s.id === b.resource_id)
  return { name: site?.identifier ?? '已删除的网站', detail: b.directory || site?.directory || '' }
}
const query = ref(String(route.query.q || ''))
const filter = ref('全部')
const rows = computed(() => items.value.map(binding => {
  const days = daysLeft(binding.expires_at, now.value)
  const remaining = days === null ? '' : days < 0 ? '已过期' : days === 0 ? '不足 24 小时' : '剩余 ' + days + ' 天'
  const state = certState(binding, now.value)
  const needsAction = state === 'failed' || state === 'expiring' || state === 'expired'
  return { binding, remaining, target: target(binding), state, needsAction }
}))
const visible = computed(() => {
  const term = query.value.trim().toLowerCase()
  return rows.value.filter(({ binding, state, target, needsAction }) => {
    if (filter.value === '待处理' && !needsAction && binding.dns?.status !== 'failed') return false
    if (filter.value === '已启用' && binding.certificate_status !== 'enabled') return false
    if (filter.value === '未启用' && state !== 'disabled') return false
    return [binding.domain, target.name, target.detail, binding.dns?.message ?? ''].some(value => value.toLowerCase().includes(term))
  })
})
function certificateAccount(b: Binding) {
  const account = accountsById.value.get(b.certificate_account_id ?? '')
  return account ? `${account.name} · ${account.provider_name}` : ''
}
async function follow(op: Operation, domain: string) {
  const result = await track(op, ...bindingMessages(op, domain), accessURL.value ? '访问入口可能已变更，请打开上方新地址确认结果。' : undefined)
  if (result) await load()
}
async function resolve(b: Binding) {
  busy.value = true
  try { await follow(await domains.resolve(b.id), b.domain) }
  catch (e) { ElMessage.error(errorText(e, '添加 DNS 解析失败')) }
  finally { busy.value = false }
}
const certificateDialog = ref(false)
const certificateBinding = ref<Binding | null>(null)
function certificate(b: Binding) {
  certificateBinding.value = b
  certificateDialog.value = true
}
async function certificateDone(result: CertificateRequestResult) {
  if (result.accessURL) accessURL.value = result.accessURL
  await follow(result.operation, result.binding.domain)
}
async function remove(b: Binding) {
  try { await ElMessageBox.confirm(`解除 ${b.domain} 的域名绑定？已有的 DNS 记录会保留。`, '解除绑定', { type: 'warning', confirmButtonText: '解除', cancelButtonText: '取消', confirmButtonClass: 'el-button--danger' }) } catch { return }
  busy.value = true
  try { await domains.remove(b.id); ElMessage.success('已解除绑定'); await load() } catch (e) { ElMessage.error(errorText(e, '解除失败')) } finally { busy.value = false }
}
const menu = (b: Binding): MenuItem[] => [
  ...(isIPAddress(b.domain) ? [] : [{ label: b.dns?.status === 'failed' ? '重试 DNS 解析' : '检查并添加 DNS 解析', icon: 'network', onSelect: () => resolve(b) } satisfies MenuItem]),
  ...(isWildcardHostname(b.domain) ? [] : [{ label: certificateActionLabel(b), icon: 'cert', onSelect: () => certificate(b) } satisfies MenuItem]),
  { label: '编辑', icon: 'edit', onSelect: () => edit(b) },
  ...(b.kind === 'panel' ? [] : [{ label: '解除绑定', icon: 'trash', danger: true, divided: true, onSelect: () => remove(b) } satisfies MenuItem]),
]
// 绑定 / 编辑对话框
const dialog = ref(false)
const editing = ref<Binding | null>(null)
const editingProjectPorts = computed(() => editing.value?.kind === 'project'
  ? projectList.value.find(project => project.id === editing.value?.resource_id)?.custom_ports
  : undefined)
function edit(b?: Binding) { editing.value = b ?? null; dialog.value = true }
async function done(result: BindResult) {
  if (result.accessURL) accessURL.value = result.accessURL
  if (result.operation) { await follow(result.operation, result.domain); return }
  ElMessage.success(editing.value ? '域名已保存' : '域名已绑定'); await load()
}
</script>
<template>
  <div class="page">
    <PageHeader title="域名与证书">
      <el-button :disabled="busy || loading" title="刷新" aria-label="刷新域名" @click="reload"><AppIcon name="refresh"/></el-button>
      <el-button @click="$router.push('/domains/dns-accounts')"><AppIcon name="network"/>DNS 账户</el-button>
      <el-button @click="$router.push('/domains/acme-accounts')"><AppIcon name="cert"/>ACME 账户</el-button>
      <el-button type="primary" :disabled="busy" @click="edit()"><AppIcon name="plus"/>绑定域名</el-button>
    </PageHeader>
    <ToolInstallNotice feature="sites" @installed="load"/>
    <div v-if="accessURL" class="banner info" role="status">
      <AppIcon name="link"/><span class="txt">面板地址已变更，证书生效后请使用 <a :href="accessURL" class="mono">{{ accessURL }}</a></span>
      <button type="button" class="icon-btn" aria-label="关闭" @click="accessURL = ''"><AppIcon name="x"/></button>
    </div>
    <OperationBanner :operation="operation" :label="operationLabel" @close="operation = null"/>
    <section class="panel list-panel">
      <ListState :loading="loading" :error="loadError" :empty="!items.length" icon="domains" title="还没有绑定域名" description="为面板、项目、程序或网站绑定域名。添加 DNS 账户后可自动设置解析。" @retry="reload">
        <template #empty-action><el-button type="primary" :disabled="busy" @click="edit()"><AppIcon name="plus"/>绑定域名</el-button></template>
        <div class="panel-h">
          <div class="segments" role="group" aria-label="筛选证书">
            <button v-for="key in ['全部','待处理','已启用','未启用']" :key="key" :aria-pressed="filter === key" @click="filter = key">{{ key }}</button>
          </div>
          <FilterField v-model="query" placeholder="搜索域名或指向目标"/>
        </div>
        <p v-if="!visible.length" class="no-match">没有匹配的域名</p>
        <div v-else class="tbl-wrap">
          <table class="rtable">
            <thead><tr><th>域名</th><th>指向目标</th><th>HTTPS 证书</th><th>到期日期</th><th>操作</th></tr></thead>
            <tbody>
              <tr v-for="{binding:b,target:destination,state,remaining,needsAction} in visible" :key="b.id">
                <td>
                  <b>{{ b.domain }}</b>
                  <span class="sub">{{ KIND[b.kind] }}</span>
                  <span v-if="b.dns" class="sub" :class="{ danger: b.dns.status === 'failed' }">DNS · {{ b.dns.message }}</span>
                </td>
                <td data-label="指向目标"><div>{{ destination.name }}<span v-if="destination.detail" class="sub">{{ destination.detail }}</span></div></td>
                <td data-label="证书">
                  <div v-if="isWildcardHostname(b.domain)"><span class="tag">仅 HTTP</span></div>
                  <div v-else>
                    <CertPill :state="state"/>
                    <span v-if="b.certificate_account_id" class="sub">{{ certificateAccount(b) }}</span>
                    <CertificateError v-if="b.certificate_error" class="sub danger" :message="b.certificate_error"/>
                  </div>
                </td>
                <td data-label="到期日期">
                  <div v-if="remaining && state !== 'failed'">{{ formatDate(b.expires_at) }}<span class="sub">{{ remaining }}</span></div>
                  <span v-else class="muted">—</span>
                </td>
                <td>
                  <div class="row-act">
                    <button v-if="needsAction" class="link" :disabled="busy" @click="certificate(b)">{{ state === 'failed' ? '重试' : '续期' }}</button>
                    <RowMenu :items="menu(b)" :label="b.domain + ' 更多操作'" :disabled="busy"/>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </ListState>
    </section>
  </div>
  <BindDomainDialog v-model:open="dialog" :binding="editing" :editing-project-ports="editingProjectPorts" @done="done"/>
  <RequestCertificateDialog v-model:open="certificateDialog" :binding="certificateBinding" @done="certificateDone"/>
</template>

<style scoped>
th:first-child { width: 28%; }
th:nth-last-child(2) { width: 132px; }
th:last-child { width: 116px; }
.sub.danger { color: var(--red); }
@media (max-width:980px) {
  tr { position: relative; }
  td:first-child { padding-right: 82px; }
  .row-act { position: absolute; right: 10px; top: 10px; }
}
</style>
