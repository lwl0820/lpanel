<script setup lang="ts">
import { computed, onMounted, reactive, ref, useId } from 'vue'
import {
  ElAlert, ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElMessage,
  ElMessageBox, ElOption, ElSelect, type FormInstance, type FormRules,
} from 'element-plus'
import { dns, dnsProviders, type DNSAccount } from '../dns-api'
import { nodeID } from '../api'
import { errorText } from '../format'
import AppIcon from '../components/AppIcon.vue'
import FilterField from '../components/FilterField.vue'
import ListState from '../components/ListState.vue'
import PageHeader from '../components/PageHeader.vue'
import RowMenu, { type MenuItem } from '../components/RowMenu.vue'

const accounts = ref<DNSAccount[]>([])
const publicIP = ref('')
const loading = ref(true)
const loadError = ref('')
const busy = ref(false)

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const data = await dns.list()
    accounts.value = data.accounts
    publicIP.value = data.public_ip
  } catch (e) { loadError.value = errorText(e, '读取 DNS 账户失败') }
  finally { loading.value = false }
}
onMounted(load)

const formId = useId()
const keyHint = useId()
const formRef = ref<FormInstance>()
const editor = ref(false)
const editing = ref<DNSAccount>()
const saveError = ref('')
const form = reactive({
  name: '', provider: 'aliyun' as DNSAccount['provider'], email: '', key_id: '', secret: '',
})
const provider = computed(() => dnsProviders[form.provider])
const needsKeys = computed(() => !editing.value || Boolean(form.key_id || form.secret))
const rules = computed<FormRules>(() => ({
  name: [{ required: true, whitespace: true, message: '请填写账户名称', trigger: ['blur', 'change'] }],
  email: [
    { required: true, message: '请填写联系邮箱', trigger: ['blur', 'change'] },
    { type: 'email', message: '请填写有效的联系邮箱', trigger: ['blur', 'change'] },
  ],
  key_id: [{ required: needsKeys.value, whitespace: true, message: '请填写' + provider.value.key, trigger: ['blur', 'change'] }],
  secret: [{ required: needsKeys.value, whitespace: true, message: '请填写' + provider.value.secret, trigger: ['blur', 'change'] }],
}))

function edit(account?: DNSAccount) {
  editing.value = account
  saveError.value = ''
  Object.assign(form, {
    name: account?.name ?? '', provider: account?.provider ?? 'aliyun',
    email: account?.email ?? '', key_id: '', secret: '',
  })
  formRef.value?.clearValidate()
  editor.value = true
}

function changeProvider() {
  form.key_id = form.secret = form.email = saveError.value = ''
  formRef.value?.clearValidate(['email', 'key_id', 'secret'])
}

async function save() {
  if (busy.value || !await formRef.value?.validate().catch(() => false)) return
  busy.value = true
  saveError.value = ''
  try {
    await dns.save(editing.value?.id ?? '', { ...form, disabled: editing.value?.disabled ?? false })
    editor.value = false
    ElMessage.success(editing.value ? 'DNS 账户已保存' : 'DNS 账户已添加')
    await load()
  } catch (e) { saveError.value = errorText(e, '保存 DNS 账户失败') }
  finally { busy.value = false }
}

async function toggle(account: DNSAccount) {
  busy.value = true
  try {
    const updated = await dns.save(account.id, { ...account, disabled: !account.disabled })
    account.disabled = updated.disabled
    ElMessage.success(updated.disabled ? '已暂停自动解析' : '已启用自动解析')
  } catch (e) { ElMessage.error(errorText(e, '更新 DNS 账户失败')) }
  finally { busy.value = false }
}

async function remove(account: DNSAccount) {
  try {
    await ElMessageBox.confirm(`删除 DNS 账户「${account.name}」？所有使用此账户的服务器将停止通过它添加解析，已有记录会保留。`, '删除账户', {
      type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消', confirmButtonClass: 'el-button--danger',
    })
  } catch { return }
  busy.value = true
  try {
    await dns.remove(account.id)
    ElMessage.success('DNS 账户已删除')
    await load()
  } catch (e) { ElMessage.error(errorText(e, '删除 DNS 账户失败')) }
  finally { busy.value = false }
}
const menu = (account: DNSAccount): MenuItem[] => [
  { label: '编辑', icon: 'edit', onSelect: () => edit(account) },
  { label: account.disabled ? '启用自动解析' : '暂停自动解析', icon: account.disabled ? 'play' : 'pause', onSelect: () => toggle(account) },
  { label: '删除', icon: 'trash', danger: true, divided: true, onSelect: () => remove(account) },
]

const showDomains = ref(false)
const selected = ref<DNSAccount>()
const loadingDomains = ref(false)
const domainError = ref('')
const names = ref<string[]>([])
const query = ref('')
const visible = computed(() => names.value.filter(name => name.includes(query.value.trim().toLowerCase())))
async function viewDomains(account: DNSAccount) {
  selected.value = account
  showDomains.value = loadingDomains.value = true
  names.value = []
  domainError.value = query.value = ''
  try { names.value = await dns.domains(account.id) }
  catch (e) { domainError.value = errorText(e, '读取托管域名失败') }
  finally { loadingDomains.value = false }
}
</script>

<template>
  <div class="page">
    <PageHeader :title="nodeID ? '主面板 DNS 账户' : 'DNS 账户管理'"
      description="通过此面板为任一服务器绑定域名时，都会使用这里已启用的账户。解析指向所选服务器的公网 IP。">
      <router-link to="/domains" class="link">域名与证书<AppIcon name="chevron"/></router-link>
      <el-button type="primary" :disabled="loading || !!loadError || busy" @click="edit()"><AppIcon name="plus"/>添加账户</el-button>
    </PageHeader>
    <div v-if="!loading && !loadError" class="inline">
      <template v-if="!nodeID"><span>本机公网 IP</span><span class="mono">{{ publicIP || '自动获取' }}</span></template>
      <router-link to="/settings" class="link">{{ nodeID ? '查看当前节点的公网 IP' : '面板设置' }}<AppIcon name="chevron"/></router-link>
    </div>
    <div class="scroll-region" :class="{ panel: !accounts.length || loading || loadError }">
      <ListState :loading="loading" :error="loadError" :empty="!accounts.length" icon="network" title="还没有 DNS 账户"
        description="接入阿里云、腾讯云、DNSPod 或 Cloudflare，绑定域名时自动添加解析。" @retry="load">
        <template #empty-action><el-button type="primary" @click="edit()"><AppIcon name="plus"/>添加账户</el-button></template>
        <div class="collection">
          <article v-for="account in accounts" :key="account.id" class="panel">
            <header>
              <div class="tile info"><AppIcon name="network"/></div>
              <div><h2>{{ account.name }}</h2><p class="sub">{{ dnsProviders[account.provider].name }}</p></div>
              <RowMenu :items="menu(account)" :label="account.name + ' 更多操作'" :disabled="busy"/>
            </header>
            <footer>
              <span :class="['pill', account.disabled ? 'idle' : 'ok']">{{ account.disabled ? '已暂停' : '自动解析' }}</span>
              <button type="button" class="link" :disabled="loadingDomains" @click="viewDomains(account)">查看域名<AppIcon name="chevron"/></button>
            </footer>
          </article>
        </div>
      </ListState>
    </div>
  </div>
  <el-dialog v-model="editor" :title="editing ? '编辑 DNS 账户' : '添加 DNS 账户'" width="min(520px, calc(100vw - 32px))"
    append-to-body :close-on-click-modal="false" :close-on-press-escape="!busy" :show-close="!busy" @closed="form.key_id = form.secret = ''">
    <el-form :id="formId" ref="formRef" :model="form" :rules="rules" :disabled="busy" :validate-on-rule-change="false"
      label-position="top" class="dialog-form" scroll-to-error novalidate @input="saveError = ''" @submit.prevent="save">
      <el-form-item label="账户名称" prop="name">
        <el-input v-model.trim="form.name" placeholder="例如 公司域名" autocomplete="off"/>
      </el-form-item>
      <el-form-item label="DNS 服务商" prop="provider">
        <el-select v-model="form.provider" :disabled="!!editing" @change="changeProvider">
          <el-option v-for="(option, id) in dnsProviders" :key="id" :label="option.name" :value="id"/>
        </el-select>
        <span :id="keyHint" class="hint">{{ provider.hint }}<template v-if="editing">凭据留空则沿用原值。</template></span>
      </el-form-item>
      <el-form-item v-if="provider.key" :label="provider.key" prop="key_id">
        <el-input v-model.trim="form.key_id" :aria-describedby="keyHint" autocomplete="off" autocapitalize="none" spellcheck="false"/>
      </el-form-item>
      <el-form-item :label="provider.secret" prop="secret">
        <el-input v-model.trim="form.secret" type="password" :aria-describedby="keyHint" autocomplete="new-password" spellcheck="false"/>
      </el-form-item>
      <el-form-item v-if="form.provider === 'dnspod'" label="联系邮箱" prop="email">
        <el-input v-model.trim="form.email" type="email" autocomplete="email" placeholder="用于 DNSPod 接口请求"/>
      </el-form-item>
      <el-alert v-if="saveError" :title="saveError" type="error" :closable="false" show-icon/>
    </el-form>
    <template #footer>
      <el-button :disabled="busy" @click="editor = false">取消</el-button>
      <el-button type="primary" native-type="submit" :form="formId" :loading="busy">{{ editing?.disabled ? '保存' : '验证并保存' }}</el-button>
    </template>
  </el-dialog>
  <el-dialog v-model="showDomains" :title="selected?.name + ' · 托管域名'" width="min(520px, calc(100vw - 32px))" append-to-body>
    <ListState :loading="loadingDomains" :error="domainError" :empty="!names.length" icon="domains" title="未找到托管域名"
      description="请确认域名已接入该服务商，并允许面板读取。" @retry="selected && viewDomains(selected)">
      <div class="inline"><FilterField v-model="query" placeholder="搜索托管域名"/><span class="muted">共 {{ visible.length }} 个</span></div>
      <ul v-if="visible.length"><li v-for="name in visible" :key="name">{{ name }}</li></ul>
      <p v-else class="no-match">没有匹配的域名</p>
    </ListState>
  </el-dialog>
</template>

<style scoped>
.mono { overflow-wrap: anywhere; }
ul { list-style: none; padding: 0; margin: 14px 0 0; max-height: 45vh; overflow-y: auto; }
li { padding: 10px 0; border-top: 1px solid var(--line); overflow-wrap: anywhere; }
</style>
