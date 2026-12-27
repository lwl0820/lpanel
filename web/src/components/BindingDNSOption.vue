<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElCheckbox } from 'element-plus'
import { nodeID } from '../api'
import { dns } from '../dns-api'

const enabled = defineModel<boolean>({ required: true })
const hasAccounts = ref(false)
const publicIP = ref('')
const loading = ref(true)
const failed = ref(false)

onMounted(async () => {
  try {
    const data = await dns.bindingOptions()
    hasAccounts.value = data.enabled
    publicIP.value = data.address
  } catch { failed.value = true }
  finally { loading.value = false }
})
</script>

<template>
  <div class="dns-option">
    <span v-if="loading" class="hint" role="status">正在读取 DNS 账户…</span>
    <template v-else-if="hasAccounts || failed">
      <el-checkbox v-model="enabled" name="auto_dns">自动添加 DNS 解析</el-checkbox>
      <p v-if="!enabled" class="hint">本次跳过自动解析，请自行确认域名指向。</p>
      <p v-else-if="failed" class="hint">暂时无法读取解析设置，绑定时会尝试匹配已启用的 DNS 账户。</p>
      <p v-else-if="nodeID" class="hint">使用主面板的 DNS 账户，解析至当前节点的公网 IP（{{ publicIP || '自动获取' }}）。已有记录会保留。</p>
      <p v-else class="hint">匹配到托管域名后，解析将指向服务器公网 IP（{{ publicIP || '自动获取' }}）。已有记录会保留。</p>
    </template>
    <p v-else class="hint">可先<router-link class="link" to="/domains/dns-accounts">{{ nodeID ? '设置主面板的 DNS 账户' : '设置 DNS 账户' }}</router-link>自动添加解析，也可以手动将域名指向当前服务器。</p>
  </div>
</template>

<style scoped>
.dns-option { margin-bottom: 12px; }
.hint { margin-top: 0; }
</style>
