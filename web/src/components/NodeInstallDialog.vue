<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import { ElAlert, ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElMessage } from 'element-plus'
import { nodeHome, nodes, type NodeCommand, type PanelNode } from '../nodes-api'
import { errorText, formatTime } from '../format'
import AppIcon from './AppIcon.vue'

const open = defineModel<boolean>('open', { required: true })
const props = defineProps<{ target?: PanelNode; items: PanelNode[] }>()
const emit = defineEmits<{ issued: [] }>()
const name = ref('')
const origin = ref('')
const command = ref<NodeCommand>()
const registered = computed(() => props.items.find(n => n.id === command.value?.id && (n.state === 'online' || n.state === 'offline')))
const saving = ref(false)
const error = ref('')
const code = useTemplateRef('code')
const nameField = useTemplateRef('nameField')
watch(open, value => {
  command.value = undefined
  if (value) {
    error.value = ''
    name.value = props.target?.name ?? ''
    origin.value = window.location.origin
  }
})
async function issue() {
  if (saving.value || !name.value.trim() || !origin.value.trim()) return
  saving.value = true
  error.value = ''
  try {
    command.value = await nodes.issue(name.value.trim(), origin.value.trim(), props.target?.id)
    emit('issued')
  } catch (e) {
    error.value = errorText(e, '生成安装命令失败')
  } finally {
    saving.value = false
  }
}
async function copyCommand() {
  if (!command.value) return
  try {
    await window.navigator.clipboard.writeText(command.value.command)
    ElMessage.success('已复制安装命令')
  } catch {
    code.value?.select()
    ElMessage.warning('命令已选中，请手动复制')
  }
}
</script>

<template>
  <el-dialog v-model="open" :title="command ? name + ' · 安装命令' : target ? '重新生成安装命令' : '添加节点'"
    width="590px" destroy-on-close :close-on-click-modal="false" :close-on-press-escape="!saving" :show-close="!saving" @opened="nameField?.focus()">
    <div v-if="registered?.state === 'online'" class="banner ok" role="status">
      <AppIcon name="check"/>已连接到 {{ registered.name }}，可以开始管理。
    </div>
    <p v-else-if="registered" class="banner info" role="status">节点已登记，正在等待连接。若长时间未上线，请检查目标服务器上的面板服务日志。</p>
    <template v-else-if="command">
      <p>在目标服务器上以 root 身份运行以下命令。安装完成后，节点会自动上线。</p>
      <textarea ref="code" class="mono" aria-label="安装命令" :value="command.command" readonly spellcheck="false" @focus="code?.select()"/>
      <p class="hint">命令仅限使用一次，有效期至 {{ formatTime(new Date(command.expires_at * 1000).toISOString()) }}。关闭后可在该节点重新生成。</p>
    </template>
    <el-form v-else id="node-install" label-position="top" :disabled="saving" @submit.prevent="issue">
      <el-form-item label="节点名称" required>
        <el-input ref="nameField" v-model="name" :disabled="!!target" placeholder="例如 上海网站服务器" autocomplete="off" required/>
      </el-form-item>
      <el-form-item label="主面板地址" required>
        <el-input v-model="origin" placeholder="https://panel.example.com:8443" autocomplete="off" spellcheck="false" required/>
        <span class="hint">填写目标服务器能访问的 HTTPS 地址，保留端口，去掉登录路径。仅本机调试可用 HTTP。</span>
      </el-form-item>
      <p class="banner info">新服务器将安装 LPanel。已有面板会保留账号和数据，接入时会重启面板服务。</p>
      <p v-if="target" class="hint">生成新命令后，之前的命令会失效。</p>
      <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon/>
    </el-form>
    <template #footer>
      <el-button :disabled="saving" @click="open = false">{{ command ? '关闭' : '取消' }}</el-button>
      <a v-if="registered?.state === 'online'" class="link" :href="nodeHome(registered.id)">进入管理<AppIcon name="arrow"/></a>
      <el-button v-else-if="command && !registered" type="primary" @click="copyCommand"><AppIcon name="copy"/>复制安装命令</el-button>
      <el-button v-else-if="!command" type="primary" native-type="submit" form="node-install" :loading="saving" :disabled="!name.trim() || !origin.trim()">生成安装命令</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
textarea { display: block; width: 100%; height: 164px; padding: 14px; margin: 14px 0; background: var(--wash); border: 1px solid var(--line); border-radius: 10px; font-size: 13px; overflow-wrap: anywhere; resize: vertical; }
.el-alert { margin-top: 14px; }
</style>
