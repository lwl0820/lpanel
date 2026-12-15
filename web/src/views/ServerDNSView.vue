<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { ElAlert, ElButton, ElForm, ElFormItem, ElInput, type InputInstance } from 'element-plus'
import { serverDNS, type ServerDNSStatus } from '../server-dns-api'
import { errorText } from '../format'
import ListState from '../components/ListState.vue'
import AppIcon from '../components/AppIcon.vue'
import PageHeader from '../components/PageHeader.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'

const status = shallowRef<ServerDNSStatus>()
const input = ref<InputInstance>()
const draft = ref('')
const validated = ref(false)
const loading = ref(true)
const action = ref<'save' | 'restore'>()
const loadError = ref('')
const actionError = ref('')
const result = ref('')
const lifetime = new AbortController()
const { signal } = lifetime

const lines = computed(() => draft.value.split('\n').map(line => line.trim()))
const servers = computed(() => lines.value.filter(Boolean))
const fieldError = computed(() => {
  if (!validated.value) return ''
  if (!servers.value.length) return '请至少填写一个 DNS 地址。'
  const maxServers = status.value?.max_servers
  if (maxServers !== undefined && servers.value.length > maxServers) {
    return `最多填写 ${maxServers} 个 DNS 地址。`
  }

  const invalid = lines.value.findIndex(address => address && !isIPAddress(address))
  return invalid < 0 ? '' : `第 ${invalid + 1} 行有误，请填写有效的 IPv4 或 IPv6 地址。`
})

function isIPAddress(address: string) {
  if (!address.includes(':')) {
    const octets = address.split('.')
    return octets.length === 4 && octets.every(octet => /^(0|[1-9][0-9]{0,2})$/.test(octet) && Number(octet) <= 255)
  }
  // 仅接受裸 IPv6 地址，由浏览器校验压缩写法和内嵌 IPv4 地址。
  if (!/^[0-9a-f:.]+$/i.test(address)) return false
  try {
    return Boolean(new window.URL(`http://[${address}]/`).hostname)
  } catch {
    return false
  }
}

async function load(resetDraft = !status.value) {
  loading.value = true
  loadError.value = ''
  try {
    const current = await serverDNS.status(signal)
    if (signal.aborted) return
    status.value = current
    if (resetDraft) draft.value = current.servers.join('\n')
  } catch (error) {
    if (!signal.aborted) loadError.value = errorText(error, '无法读取当前 DNS 设置')
  } finally {
    loading.value = false
  }
}

async function change(kind: 'save' | 'restore') {
  if (loading.value || action.value || !status.value) return
  if (kind === 'save') {
    if (!status.value.can_edit || loadError.value) return
    validated.value = true
    if (fieldError.value) {
      await nextTick()
      input.value?.focus()
      return
    }
  } else if (!status.value.can_restore) {
    return
  }

  action.value = kind
  actionError.value = ''
  result.value = ''
  try {
    const current = kind === 'save'
      ? await serverDNS.save(servers.value, signal)
      : await serverDNS.restore(signal)
    if (signal.aborted) return
    status.value = current
    draft.value = current.servers.join('\n')
    validated.value = false
    result.value = kind === 'save' ? 'DNS 设置已保存。' : '已恢复修改前的 DNS 设置。'
  } catch (error) {
    if (!signal.aborted) {
      actionError.value = errorText(error, kind === 'save' ? '保存 DNS 设置失败' : '恢复 DNS 设置失败')
      await load(false)
    }
  } finally {
    action.value = undefined
  }
}

onMounted(() => { void load() })
onBeforeUnmount(() => lifetime.abort())
</script>

<template>
  <div class="page">
    <PageHeader title="DNS 设置">
      <el-button :disabled="!!action || loading" @click="load()"><AppIcon name="refresh"/>重新读取</el-button>
    </PageHeader>
    <ListState :loading="loading && !status" :error="status ? '' : loadError" @retry="load()">
      <template v-if="status">
        <el-alert v-if="loadError" :title="loadError" role="alert" type="error" :closable="false" show-icon/>
        <el-alert v-if="actionError" :title="actionError" role="alert" type="error" :closable="false" show-icon/>
        <p v-if="result" role="status" class="banner ok"><AppIcon name="check"/>{{ result }}</p>
        <ToolInstallNotice feature="dns" :missing="status.missing_tools ?? []" :disabled="!!action || loading" @installed="load(true)"/>
        <div class="settings-grid">
          <section class="summary-box" :aria-busy="loading">
            <h2><AppIcon name="network"/>当前使用的 DNS</h2>
            <ol v-if="status.servers.length">
              <li v-for="(address,i) in status.servers" :key="i">
                <span>{{ i + 1 }}</span><strong class="mono">{{ address }}</strong>
              </li>
            </ol>
            <p v-else>未读到当前使用的 DNS 地址。</p>
            <p v-if="!status.missing_tools?.length && (status.message || !status.can_edit)">{{ status.message || '当前服务器的 DNS 设置无法通过面板修改。' }}</p>
          </section>
          <section v-if="status.can_edit || status.can_restore" class="panel">
            <el-form v-if="status.can_edit" label-position="top" class="panel-b" @submit.prevent="change('save')">
              <el-form-item label="默认 DNS 地址" for="server-dns-addresses" :validate-status="fieldError ? 'error' : undefined">
                <el-input id="server-dns-addresses" ref="input" v-model="draft" type="textarea" class="mono-input" :rows="5"
                  spellcheck="false" autocapitalize="off" :disabled="!!action || loading || !!loadError"
                  :aria-invalid="!!fieldError" :aria-describedby="fieldError ? 'server-dns-help server-dns-error' : 'server-dns-help'"/>
                <span id="server-dns-help" class="hint">每行填写一个 IPv4 或 IPv6 地址{{ status.max_servers === undefined ? '。' : '，最多 ' + status.max_servers + ' 个。' }}</span>
                <span v-if="fieldError" id="server-dns-error" role="alert" class="form-error">{{ fieldError }}</span>
              </el-form-item>
              <el-button type="primary" native-type="submit" :loading="action === 'save'" :disabled="!!action || loading || !!loadError">保存设置</el-button>
            </el-form>
            <div v-if="status.can_restore" class="panel-f">
              <span class="muted">恢复到首次通过面板修改前的 DNS 设置。</span>
              <el-button :loading="action === 'restore'" :disabled="!!action || loading" @click="change('restore')">恢复原设置</el-button>
            </div>
          </section>
        </div>
      </template>
    </ListState>
  </div>
</template>

<style scoped>
ol { margin: 20px 0 0; list-style: none; padding: 0; }
li { display: flex; gap: 12px; align-items: center; }
li + li { padding-top: 14px; }
li span { display: grid; place-items: center; width: 25px; height: 25px; flex: none; background: var(--surface); border-radius: 8px; color: var(--accent); }
li strong { font-size: 15px; }
.summary-box p { margin-top: 18px; overflow-wrap: anywhere; }
</style>
