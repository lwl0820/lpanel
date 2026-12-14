<script setup lang="ts">
import { computed, nextTick, onMounted, ref, useId, useTemplateRef } from 'vue'
import { ElAlert, ElButton, ElForm, ElFormItem, ElInput, ElMessage } from 'element-plus'
import { APIError } from '../api'
import { domains, panelLoginURL, type Access } from '../domain-api'
import { errorText } from '../format'
import ListState from './ListState.vue'
import AppIcon from './AppIcon.vue'
const access = ref<Access | null>(null)
const loading = ref(true)
const loadError = ref('')
const loginPath = ref('')
const hintId = useId()
const pathErrorId = useId()
const pathInput = useTemplateRef('pathInput')
const addressLink = useTemplateRef('addressLink')
const saving = ref(false)
const saveError = ref('')
const pathError = ref('')
async function load() {
  loading.value = true; loadError.value = ''
  try {
    access.value = await domains.access()
    loginPath.value = access.value.login_path || ''
  } catch (e) { loadError.value = errorText(e, '读取访问设置失败') } finally { loading.value = false }
}
onMounted(load)
const url = computed(() => access.value ? panelLoginURL(access.value) : '')
async function saveLoginPath() {
  if (saving.value) return
  saving.value = true
  saveError.value = ''
  pathError.value = ''
  try {
    access.value = await domains.setLoginPath(loginPath.value)
    loginPath.value = access.value.login_path
    ElMessage.success('登录地址已保存')
  } catch (e) {
    if (e instanceof APIError && e.code === 'invalid_login_path') pathError.value = e.message
    else saveError.value = errorText(e, '保存登录路径失败')
  } finally { saving.value = false }
  if (pathError.value) {
    await nextTick()
    pathInput.value?.focus()
  }
}
async function copyAddress() {
  try {
    await window.navigator.clipboard.writeText(url.value)
    ElMessage.success('登录地址已复制')
  } catch {
    const selection = window.getSelection()
    if (selection && addressLink.value) {
      const range = document.createRange()
      range.selectNodeContents(addressLink.value)
      selection.removeAllRanges()
      selection.addRange(range)
    }
    ElMessage.warning('无法自动复制，请手动复制上方的登录地址')
  }
}
</script>
<template>
  <ListState :loading="loading" :error="loadError" @retry="load">
    <div v-if="access" class="settings-grid">
      <section class="summary-box">
        <h2><AppIcon name="link"/>登录地址</h2>
        <a ref="addressLink" :href="url" class="text-link mono">{{ url }}</a>
        <el-button @click="copyAddress"><AppIcon name="copy"/>复制登录地址</el-button>
      </section>
      <div class="page">
        <section class="panel">
          <div class="panel-h"><h2>登录入口</h2></div>
          <el-form class="panel-b" label-position="top" :disabled="saving" @submit.prevent="saveLoginPath">
            <el-form-item label="登录路径" :validate-status="pathError ? 'error' : ''">
              <el-input ref="pathInput" v-model="loginPath" name="login_path" class="mono-input" placeholder="/abcdef"
                autocomplete="off" autocapitalize="none" autocorrect="off" :spellcheck="false"
                :aria-describedby="pathError ? hintId + ' ' + pathErrorId : hintId" :aria-invalid="!!pathError" @update:model-value="pathError = ''"/>
              <span :id="hintId" class="hint">例如 /abcdef。留空时直接访问面板地址即可登录。</span>
              <span v-if="pathError" :id="pathErrorId" class="err-line" role="alert">{{ pathError }}</span>
            </el-form-item>
            <el-form-item v-if="saveError"><el-alert :title="saveError" type="error" :closable="false" show-icon/></el-form-item>
            <el-button native-type="submit" type="primary" :loading="saving">保存登录路径</el-button>
          </el-form>
        </section>
        <section class="panel panel-b">
          <div class="setting-line">
            <div><b>面板域名</b><p class="sub">{{ access.panel_domain || '尚未绑定' }}</p></div>
            <router-link to="/domains" class="link">{{ access.panel_domain ? '域名与证书' : '去绑定面板域名' }}<AppIcon name="chevron"/></router-link>
          </div>
          <div class="setting-line">
            <div><b>证书账户</b><p class="sub">管理申请 HTTPS 证书时使用的账户。</p></div>
            <router-link to="/domains/acme-accounts" class="link">ACME 账户管理<AppIcon name="chevron"/></router-link>
          </div>
        </section>
      </div>
    </div>
  </ListState>
</template>

<style scoped>
.summary-box a { display: block; font-size: 16px; margin: 18px 0; color: var(--ink); }
</style>
