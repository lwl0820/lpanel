<script setup lang="ts">
import { computed, nextTick, onMounted, ref, useId, useTemplateRef } from 'vue'
import { ElAlert, ElButton, ElForm, ElFormItem, ElInput, ElSwitch, ElMessage } from 'element-plus'
import { mcp, type MCPSettings, type MCPToken } from '../mcp-api'
import { nodeID } from '../api'
import { domains, panelLoginURL, type Access } from '../domain-api'
import { errorText } from '../format'
import ListState from './ListState.vue'
import AppIcon from './AppIcon.vue'

const settings = ref<MCPSettings>()
const loading = ref(true)
const loadError = ref('')
const actionError = ref('')
const pending = ref<'' | 'toggle' | 'create' | 'revoke'>('')
const name = ref('')
const issuedToken = ref('')
const revokeTarget = ref<MCPToken>()
const revokeDialog = useTemplateRef('revokeDialog')
const switchId = useId()
const nameHintId = useId()
const revokeTitleId = useId()
const access = ref<Access>()
const endpoint = computed(() => {
  const base = access.value ? panelLoginURL(access.value) : window.location.origin
  return settings.value && base ? new window.URL(settings.value.path, base).href : ''
})

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    if (nodeID) access.value = await domains.access()
    settings.value = await mcp.settings()
  } catch (e) {
    loadError.value = errorText(e, '读取 MCP 设置失败')
  } finally {
    loading.value = false
  }
}
onMounted(load)

async function setEnabled(value: string | number | boolean) {
  pending.value = 'toggle'
  actionError.value = ''
  try {
    settings.value = await mcp.setEnabled(value === true)
  } catch (e) {
    actionError.value = errorText(e, '保存 MCP 设置失败')
  } finally {
    pending.value = ''
  }
}

async function createToken() {
  const tokenName = name.value.trim()
  if (!tokenName || pending.value || issuedToken.value) return
  pending.value = 'create'
  actionError.value = ''
  try {
    const result = await mcp.createToken(tokenName)
    issuedToken.value = result.token
    name.value = ''
    await load()
  } catch (e) {
    actionError.value = errorText(e, '签发令牌失败')
  } finally {
    pending.value = ''
  }
}

async function confirmRevoke(token: MCPToken) {
  revokeTarget.value = token
  await nextTick()
  revokeDialog.value?.showModal()
}

async function revokeToken() {
  if (!revokeTarget.value || pending.value) return
  revokeDialog.value?.close()
  pending.value = 'revoke'
  actionError.value = ''
  try {
    await mcp.revokeToken(revokeTarget.value.id)
    await load()
    ElMessage.success('令牌已撤销')
  } catch (e) {
    actionError.value = errorText(e, '撤销令牌失败')
  } finally {
    pending.value = ''
  }
}

async function copyText(value: string, label: string) {
  try {
    await window.navigator.clipboard.writeText(value)
    ElMessage.success(`${label}已复制`)
  } catch {
    ElMessage.warning(`请手动复制${label}`)
  }
}
</script>

<template>
  <div class="page">
    <section v-if="issuedToken" class="panel panel-b issued">
      <el-alert title="令牌仅显示这一次，请复制并妥善保管。" type="warning" :closable="false" show-icon/>
      <code>{{ issuedToken }}</code>
      <div class="actions">
        <el-button type="primary" @click="copyText(issuedToken, '令牌')"><AppIcon name="copy"/>复制令牌</el-button>
        <el-button @click="issuedToken = ''">关闭令牌展示</el-button>
      </div>
    </section>
    <ListState :loading="loading" :error="loadError" @retry="load">
      <el-alert v-if="actionError" :title="actionError" type="error" :closable="false" show-icon/>
      <div v-if="settings" class="settings-grid">
        <section class="panel">
          <div class="panel-h">
            <h2><label :for="switchId">启用 MCP</label></h2>
            <el-switch :id="switchId" :model-value="settings.enabled" :loading="pending === 'toggle'"
              :disabled="!!pending || (!settings.enabled && !settings.tokens.length)" @change="setEnabled"/>
          </div>
          <div class="panel-b">
            <p v-if="!settings.tokens.length" class="banner info">签发令牌后即可启用 MCP。</p>
            <h3>连接地址</h3>
            <code>{{ endpoint }}</code>
            <el-button size="small" @click="copyText(endpoint, '连接地址')"><AppIcon name="copy"/>复制连接地址</el-button>
            <p class="hint">通过公网连接时，请使用启用了 HTTPS 的面板地址。</p>
            <h3>传输方式</h3>
            <p>Streamable HTTP</p>
            <h3>鉴权请求头</h3>
            <code>Authorization: Bearer &lt;令牌&gt;</code>
          </div>
        </section>
        <section class="panel">
          <div class="panel-h"><h2>客户端令牌 <span class="tag">{{ settings.tokens.length }}</span></h2></div>
          <el-form label-position="top" class="panel-b" :disabled="!!pending || !!issuedToken" @submit.prevent="createToken">
            <el-form-item label="令牌名称" required>
              <el-input v-model="name" name="mcp_token_name" placeholder="例如 运维助手" required :aria-describedby="nameHintId"/>
              <span :id="nameHintId" class="hint">建议每个客户端使用单独的令牌。每枚令牌都可调用全部 MCP 工具，能访问的宿主机文件与面板管理员相同。</span>
            </el-form-item>
            <el-button native-type="submit" type="primary" :disabled="!name.trim() || !!issuedToken" :loading="pending === 'create'"><AppIcon name="key"/>签发令牌</el-button>
          </el-form>
          <div v-for="token in settings.tokens" :key="token.id" class="panel-f">
            <b>{{ token.name }}</b>
            <el-button text type="danger" :aria-label="'撤销令牌 ' + token.name" :disabled="!!pending" :loading="pending === 'revoke' && token.id === revokeTarget?.id" @click="confirmRevoke(token)">撤销</el-button>
          </div>
        </section>
      </div>
    </ListState>
  </div>
  <dialog ref="revokeDialog" class="panel mcp-revoke-dialog" :aria-labelledby="revokeTitleId">
    <div class="panel-h"><h2 :id="revokeTitleId">撤销令牌</h2></div>
    <div class="panel-b form">
      <p>撤销「{{ revokeTarget?.name }}」后，使用此令牌的客户端将立即失去访问权限。</p>
      <p v-if="settings?.enabled && settings.tokens.length === 1">这是最后一枚令牌，撤销后 MCP 将自动关闭。</p>
    </div>
    <div class="panel-f">
      <el-button autofocus @click="revokeDialog?.close()">取消</el-button>
      <el-button type="danger" @click="revokeToken">撤销令牌</el-button>
    </div>
  </dialog>
</template>

<style scoped>
code { display: block; padding: 10px 12px; background: var(--wash); color: var(--ink); border-radius: 8px; margin: 10px 0; user-select: all; }
h3 { font-size: 14px; margin-bottom: 6px; }
h3:not(:first-child) { margin-top: 20px; }
.panel-f b { overflow-wrap: anywhere; }
.mcp-revoke-dialog p { overflow-wrap: anywhere; }
.mcp-revoke-dialog p + p { margin-top: 8px; }
</style>
