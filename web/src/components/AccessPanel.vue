<script setup lang="ts">
import { computed, nextTick, onMounted, ref, useId, useTemplateRef } from 'vue'
import { ElAlert, ElButton, ElForm, ElFormItem, ElInput, ElMessage, ElRadioButton, ElRadioGroup } from 'element-plus'
import { APIError, nodeID } from '../api'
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
const ipMode = ref<'auto' | 'manual'>('auto')
const publicIP = ref('')
const detectedIP = ref('')
const detecting = ref(false)
const detectError = ref('')
const savingIP = ref(false)
const ipError = ref('')
const ipHintId = useId()
async function load() {
  loading.value = true; loadError.value = ''
  try {
    access.value = await domains.access()
    loginPath.value = access.value.login_path || ''
    publicIP.value = access.value.public_ip || ''
    ipMode.value = publicIP.value ? 'manual' : 'auto'
    if (ipMode.value === 'auto') void detectIP()
  } catch (e) { loadError.value = errorText(e, '读取访问设置失败') } finally { loading.value = false }
}
onMounted(load)
const url = computed(() => access.value ? panelLoginURL(access.value) : '')
async function detectIP() {
  if (detecting.value) return
  detecting.value = true
  detectedIP.value = ''
  detectError.value = ''
  try { detectedIP.value = (await domains.detectPublicIP()).public_ip }
  catch (e) { detectError.value = errorText(e, '无法自动获取公网 IP，请手动指定') }
  finally { detecting.value = false }
}
function changeIPMode() {
  ipError.value = ''
  if (ipMode.value === 'auto') void detectIP()
  else if (!publicIP.value) publicIP.value = detectedIP.value
}
async function saveIP() {
  if (ipMode.value === 'manual' && !publicIP.value) {
    ipError.value = '请填写公网 IPv4 或 IPv6 地址'
    return
  }
  savingIP.value = true
  ipError.value = ''
  try {
    access.value = await domains.setPublicIP(ipMode.value === 'auto' ? '' : publicIP.value)
    publicIP.value = access.value.public_ip || ''
    ElMessage.success(publicIP.value ? '服务器公网 IP 已保存' : '已启用自动获取公网 IP')
  } catch (e) { ipError.value = errorText(e, '保存公网 IP 失败') }
  finally { savingIP.value = false }
}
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
      <div class="page">
        <section class="summary-box">
          <h2><AppIcon name="link"/>登录地址</h2>
          <a ref="addressLink" :href="url" class="text-link mono">{{ url }}</a>
          <el-button @click="copyAddress"><AppIcon name="copy"/>复制登录地址</el-button>
        </section>
        <section class="panel">
          <div class="panel-h"><h2>服务器公网 IP</h2></div>
          <el-form class="panel-b" label-position="top" :disabled="savingIP" @submit.prevent="saveIP">
            <el-form-item>
              <el-radio-group v-model="ipMode" aria-label="公网 IP 获取方式" @change="changeIPMode">
                <el-radio-button value="auto">自动获取</el-radio-button>
                <el-radio-button value="manual">手动指定</el-radio-button>
              </el-radio-group>
            </el-form-item>
            <el-form-item v-if="ipMode === 'auto'">
              <div class="inline">
                <span v-if="detecting" role="status">正在获取公网 IP…</span>
                <span v-else-if="detectError" class="err-line" role="alert">{{ detectError }}</span>
                <span v-else class="mono">{{ detectedIP }}</span>
                <button type="button" class="link" :disabled="detecting || savingIP" @click="detectIP"><AppIcon name="refresh"/>重新获取</button>
              </div>
              <span class="hint">优先使用网卡上的公网地址，找不到时通过 ipify 查询服务器出口 IP。</span>
            </el-form-item>
            <el-form-item v-else label="公网 IPv4 或 IPv6 地址" :validate-status="ipError ? 'error' : ''">
              <el-input v-model.trim="publicIP" name="public_ip" class="mono-input" placeholder="填写服务器的公网 IP"
                autocomplete="off" autocapitalize="none" :spellcheck="false" :aria-describedby="ipHintId" @update:model-value="ipError = ''"/>
            </el-form-item>
            <p :id="ipHintId" class="hint ip-hint">为这台服务器绑定域名时，解析将指向此地址。修改后，已有记录会保留。</p>
            <el-form-item v-if="ipError"><el-alert :title="ipError" type="error" :closable="false" show-icon/></el-form-item>
            <el-button native-type="submit" type="primary" :loading="savingIP" :disabled="ipMode === 'auto' && (detecting || !!detectError)">保存公网 IP</el-button>
          </el-form>
        </section>
      </div>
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
            <div><b>DNS 账户</b><p class="sub">{{ nodeID ? '使用主面板的账户为当前节点添加解析。' : '绑定域名时自动添加解析。' }}</p></div>
            <router-link to="/domains/dns-accounts" class="link">DNS 账户管理<AppIcon name="chevron"/></router-link>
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
html.dark .el-radio-button { --el-radio-button-checked-text-color: var(--surface); }
.ip-hint { margin: 0 0 16px; }
.mono { overflow-wrap: anywhere; }
</style>
