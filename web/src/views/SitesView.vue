<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, useId, watch } from 'vue'
import {
  ElAlert, ElButton, ElCheckbox, ElDialog, ElForm, ElFormItem,
  ElInput, ElMessage, ElMessageBox, type FormInstance, type FormRules,
} from 'element-plus'
import { useRoute, useRouter } from 'vue-router'
import { sites, type Site } from '../sites-api'
import { bindingMessages, domains, isWildcardHostname, type Binding } from '../domain-api'
import { useOperation } from '../useOperation'
import { errorText } from '../format'
import AppIcon from '../components/AppIcon.vue'
import FilterField from '../components/FilterField.vue'
import PageHeader from '../components/PageHeader.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'
import ListState from '../components/ListState.vue'
import RowMenu, { type MenuItem } from '../components/RowMenu.vue'
import OperationBanner from '../components/OperationBanner.vue'
import CertificateError from '../components/CertificateError.vue'
import BindDomainDialog, { type BindPreset, type BindResult } from '../components/BindDomainDialog.vue'
import AcmeAccountSelect from '../components/AcmeAccountSelect.vue'
import BindingDNSOption from '../components/BindingDNSOption.vue'
const items = ref<Site[]>([])
const bindings = ref<Binding[]>([])
const loading = ref(true)
const loadError = ref('')
const { operation, label: operationLabel, busy, track } = useOperation(domains.operation)
async function load(pendingBindings: Binding[] = []) {
  loadError.value = ''
  try {
    const [siteList, bindingList] = await Promise.all([sites.list(), domains.list()])
    items.value = siteList
    // 证书操作完成前，刚创建的网站按绑定时的 HTTP 状态展示。
    const pendingById = new Map(pendingBindings.map(binding => [binding.id, binding]))
    bindings.value = bindingList.map(binding => pendingById.get(binding.id) ?? binding)
  } catch (e) {
    loadError.value = errorText(e, '读取网站失败')
  } finally {
    loading.value = false
  }
}
// 概览跳转时带 ?new=1，直接打开新建
const route = useRoute()
const router = useRouter()
onMounted(() => { void load(); if (route.query.new) { edit(); void router.replace('/sites') } })
async function reload() { loading.value = true; await load() }
const domainsOf = (id: string) => bindings.value.filter(b => b.kind === 'site' && b.resource_id === id)
const query = ref(String(route.query.q || ''))
const visible = computed(() => {
  const term = query.value.trim().toLowerCase()
  return items.value.filter(item => [item.identifier, item.directory, item.note, ...domainsOf(item.id).map(b => b.domain)]
    .some(value => value.toLowerCase().includes(term)))
})
async function remove(item: Site) {
  try { await ElMessageBox.confirm('删除网站将解除域名绑定，服务器上的内容目录会保留。', `删除 ${item.identifier}`, { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消', confirmButtonClass: 'el-button--danger' }) } catch { return }
  busy.value = true
  try { await sites.remove(item.id); ElMessage.success('网站已删除'); await load() } catch (e) { ElMessage.error(errorText(e, '删除失败')) } finally { busy.value = false }
}
const menu = (item: Site): MenuItem[] => [
  { label: '绑定域名', icon: 'link', onSelect: () => bind(item) },
  { label: '删除网站', icon: 'trash', danger: true, divided: true, onSelect: () => remove(item) },
]
// 网站对话框
const editor = ref(false)
const editorError = ref('')
const selected = ref<Site | null>(null)
const form = reactive({ identifier: '', directory: '', spa: false, note: '', hostnames: '', autoDNS: true, auto_certificate: false, accountId: '' })
const formRef = ref<FormInstance>()
const hostnamesHintId = useId()
const hostnamesErrorId = useId()
const hostnamesError = computed(() => {
  const field = formRef.value?.getField('hostnames')
  return field?.validateState === 'error' ? field.validateMessage : ''
})
let hostnamesEdited = false
let identifierEdited = false
const hostnames = computed(() => form.hostnames.split('\n').map(line => line.trim()).filter(Boolean))
const hasWildcard = computed(() => hostnames.value.some(isWildcardHostname))
const hasOrdinaryHostname = computed(() => hostnames.value.some(host => !isWildcardHostname(host)))
const requestsCertificate = computed(() => !selected.value && hasOrdinaryHostname.value && form.auto_certificate)
watch(hostnames, value => {
  if (value.length) formRef.value?.clearValidate('hostnames')
  if (!selected.value && !identifierEdited) form.identifier = (value[0] ?? '').toLowerCase().replace(/\.$/, '')
})
watch(requestsCertificate, value => { if (!value) form.accountId = '' })
const rules = computed<FormRules>(() => ({
  hostnames: [{ required: true, whitespace: true, message: '请至少填写一个主机名' }],
  identifier: [{ required: true, whitespace: true, message: '请填写网站标识', trigger: ['blur', 'change'] }],
  directory: selected.value ? [{ required: true, whitespace: true, message: '请填写网页目录', trigger: ['blur', 'change'] }] : [],
}))
const saving = ref(false)
function edit(item?: Site) {
  selected.value = item ?? null; editorError.value = ''
  hostnamesEdited = false
  identifierEdited = false
  Object.assign(form, {
    identifier: item?.identifier ?? '',
    directory: item?.directory ?? '',
    spa: item?.spa ?? false,
    note: item?.note ?? '',
    hostnames: '',
    autoDNS: true,
    auto_certificate: false,
    accountId: '',
  })
  formRef.value?.clearValidate()
  editor.value = true
}
async function save() {
  if (saving.value || (requestsCertificate.value && !form.accountId)) return
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) {
    await nextTick()
    const field = formRef.value?.fields.find(field => field.validateState === 'error')?.$el
    const input = field?.querySelector('input') ?? field?.querySelector('textarea')
    input?.focus()
    return
  }
  if (saving.value) return
  saving.value = true; editorError.value = ''
  const value = { identifier: form.identifier.trim(), directory: form.directory.trim(), spa: form.spa, note: form.note }
  try {
    if (selected.value) {
      await sites.update(selected.value.id, value)
      editor.value = false
      ElMessage.success('网站已保存')
      await load()
      return
    }
    const result = await sites.create({
      ...value,
      hostnames: hostnames.value,
      skip_dns: !form.autoDNS,
      auto_certificate: requestsCertificate.value,
      acme_account_id: requestsCertificate.value ? form.accountId : undefined,
    })
    editor.value = false
    if (result.certificate_error) {
      ElMessage.warning(`网站已创建，主机名已绑定。${result.certificate_error}`)
    } else {
      ElMessage.success('网站已创建，主机名已绑定')
    }
    await load(result.operation ? result.bindings : undefined)
    if (result.operation) {
      void track(result.operation, ...bindingMessages(result.operation, result.identifier)).then(status => {
        if (status) return load()
      })
    }
  } catch (e) {
    editorError.value = errorText(e, '保存失败')
  } finally {
    saving.value = false
  }
}
const editorTitle = computed(() => selected.value ? `编辑 ${selected.value.identifier}` : '新建静态网站')
// 绑定后跟踪自动解析和证书申请。
const binding = ref(false)
const preset = ref<BindPreset | null>(null)
function bind(item: Site) { preset.value = { kind: 'site', id: item.id, name: item.identifier }; binding.value = true }
async function bound(result: Pick<BindResult, 'operation' | 'domain'>) {
  if (!result.operation) { ElMessage.success('域名已绑定'); await load(); return }
  if (await track(result.operation, ...bindingMessages(result.operation, result.domain))) await load()
}
</script>
<template>
  <div class="page">
    <PageHeader title="静态网站">
      <FilterField v-if="items.length" v-model="query" placeholder="搜索网站、目录或域名"/>
      <el-button title="刷新" aria-label="刷新网站" :disabled="busy || loading" @click="reload"><AppIcon name="refresh"/></el-button>
      <el-button type="primary" :disabled="busy" @click="edit()"><AppIcon name="plus"/>新建网站</el-button>
    </PageHeader>
    <ToolInstallNotice feature="sites" @installed="load()"/>
    <OperationBanner :operation="operation" :label="operationLabel" @close="operation = null"/>
    <div class="scroll-region" :class="{ panel: loading || loadError || !items.length }">
      <ListState :loading="loading" :error="loadError" :empty="!items.length" icon="sites" title="还没有静态网站" description="指定服务器上的网页目录，或新建网站后再上传文件。" @retry="reload">
        <template #empty-action><el-button type="primary" :disabled="busy" @click="edit()"><AppIcon name="plus"/>新建网站</el-button></template>
        <p v-if="!visible.length" class="no-match">没有匹配的网站</p>
        <div class="collection">
          <article v-for="item in visible" :key="item.id" class="panel">
            <header>
              <div class="tile"><AppIcon name="sites"/></div>
              <div><h2>{{ item.identifier }}</h2><span class="sub">{{ item.spa ? '单页应用' : '普通网站' }}</span></div>
              <RowMenu :items="menu(item)" :label="item.identifier + ' 更多操作'" :disabled="busy"/>
            </header>
            <div class="panel-b">
              <p v-if="item.note" class="note">{{ item.note }}</p>
              <div v-for="b in domainsOf(item.id)" :key="b.id" class="site-domain">
                <template v-if="isWildcardHostname(b.domain)">{{ b.domain }} <span class="tag">仅 HTTP</span></template>
                <template v-else>
                  <a :href="(b.certificate_status === 'enabled' ? 'https' : 'http') + '://' + b.domain" class="text-link" target="_blank" rel="noopener">{{ b.domain }} <AppIcon name="external"/></a>
                  <span v-if="b.certificate_status === 'enabled'" class="tag ok">HTTPS</span>
                  <span v-else-if="b.certificate_status === 'failed'" class="tag bad">HTTPS 未启用</span>
                  <CertificateError v-if="b.certificate_error" class="err-line" :message="b.certificate_error"/>
                </template>
                <router-link v-if="b.dns?.status === 'failed' || b.dns?.status === 'unmatched'"
                  :to="{ path: '/domains', query: { q: b.domain } }" class="link" :title="b.dns.message">
                  {{ b.dns.status === 'failed' ? '解析失败' : '需确认解析' }}<AppIcon name="chevron"/>
                </router-link>
              </div>
              <button v-if="!domainsOf(item.id).length" class="link" :disabled="busy" @click="bind(item)"><AppIcon name="plus"/>绑定域名</button>
            </div>
            <footer>
              <router-link class="directory" :to="{ path: '/server/files', query: { path: item.directory } }" :title="'打开目录 ' + item.directory">
                <AppIcon name="folder"/><span class="mono">{{ item.directory }}</span>
              </router-link>
              <el-button size="small" :disabled="busy" @click="edit(item)">编辑</el-button>
            </footer>
          </article>
        </div>
      </ListState>
    </div>
  </div>
  <el-dialog v-model="editor" :title="editorTitle" class="site-editor" width="min(520px, calc(100vw - 32px))" :close-on-click-modal="false" :close-on-press-escape="!saving" :show-close="!saving" append-to-body>
    <el-form id="site-form" ref="formRef" :model="form" :rules="rules" :disabled="saving" :validate-on-rule-change="false" label-position="top" class="dialog-form" scroll-to-error novalidate @submit.prevent="save">
      <el-form-item v-if="!selected" label="主机名" prop="hostnames" :show-message="false">
        <span :id="hostnamesHintId" class="hint">每行填写一个主机名，可填多个。</span>
        <el-input
          v-model="form.hostnames"
          name="hostnames"
          type="textarea"
          :rows="3"
          placeholder="例如 blog.example.com"
          autocomplete="off"
          autocorrect="off"
          autocapitalize="none"
          spellcheck="false"
          required
          :validate-event="false"
          :aria-invalid="Boolean(hostnamesError)"
          :aria-describedby="hostnamesError ? `${hostnamesHintId} ${hostnamesErrorId}` : hostnamesHintId"
          @input="hostnamesEdited = true"
          @blur="hostnamesEdited && formRef?.validateField('hostnames').catch(() => false)"
        />
        <div v-if="hostnamesError" :id="hostnamesErrorId" class="el-form-item__error">{{ hostnamesError }}</div>
      </el-form-item>
      <el-form-item label="网站标识" prop="identifier">
        <el-input v-model="form.identifier" name="identifier" maxlength="253" autocorrect="off" autocapitalize="none" spellcheck="false" required :aria-describedby="selected ? undefined : 'site-identifier-hint'" @input="identifierEdited = true"/>
        <span v-if="!selected" id="site-identifier-hint" class="hint">默认使用第一个主机名，可修改为其他唯一标识。</span>
      </el-form-item>
      <el-form-item :label="selected ? '网页目录' : '网页目录（可选）'" prop="directory">
        <el-input v-model="form.directory" name="directory" class="mono-input" placeholder="/srv/www/example" spellcheck="false" aria-describedby="site-directory-hint" :required="Boolean(selected)"/>
        <span id="site-directory-hint" class="hint">{{ selected ? '填写服务器上已有目录的绝对路径。' : '留空将按网站标识创建目录，也可填写服务器上已有目录的绝对路径。' }}</span>
      </el-form-item>
      <el-form-item label="备注（可选）" prop="note">
        <el-input v-model="form.note" name="note" type="textarea" :rows="2"/>
      </el-form-item>
      <BindingDNSOption v-if="editor && !selected" v-model="form.autoDNS"/>
      <el-checkbox v-if="!selected && hasOrdinaryHostname" v-model="form.auto_certificate" name="auto_certificate">自动申请 HTTPS 证书</el-checkbox>
      <p v-if="!selected && hasWildcard" class="hint">{{ hasOrdinaryHostname ? '通配符主机名仅支持 HTTP，自动申请证书仅适用于普通域名。' : '通配符主机名仅支持 HTTP。' }}</p>
      <AcmeAccountSelect v-if="editor && requestsCertificate" v-model="form.accountId"/>
      <p v-if="requestsCertificate" class="hint">申请证书需要公网 80 端口可达。</p>
      <el-form-item>
        <el-checkbox v-model="form.spa" name="spa">单页应用（找不到的路径都返回 index.html）</el-checkbox>
      </el-form-item>
      <el-alert v-if="editorError" :title="editorError" type="error" :closable="false" show-icon/>
    </el-form>
    <template #footer><el-button :disabled="saving" @click="editor = false">取消</el-button><el-button type="primary" native-type="submit" form="site-form" :loading="saving" :disabled="requestsCertificate && !form.accountId">{{ selected ? '保存' : '创建' }}</el-button></template>
  </el-dialog>
  <BindDomainDialog v-model:open="binding" :preset="preset" @done="bound"/>
</template>

<style scoped>
.site-domain { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; padding-block: 4px; }
.site-domain .icon { height: 14px; width: 14px; }
.note { white-space: pre-wrap; margin-bottom: 10px; }
.directory { min-width: 0; flex: 1; display: flex; align-items: center; gap: 8px; color: var(--muted); }
.directory:hover { color: var(--accent); }
.directory .mono { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
</style>
