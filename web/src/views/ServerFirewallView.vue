<script setup lang="ts">
import { computed, onMounted, reactive, ref, shallowRef } from 'vue'
import { ElAlert, ElButton, ElForm, ElFormItem, ElInput, ElOption, ElSelect, ElMessage, ElMessageBox } from 'element-plus'
import { serverFirewall, type FirewallRule, type FirewallRuleInput, type FirewallStatus } from '../server-firewall-api'
import { errorText } from '../format'
import { nodeID } from '../api'
import AppIcon from '../components/AppIcon.vue'
import ListState from '../components/ListState.vue'
import PageHeader from '../components/PageHeader.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'

const status = shallowRef<FirewallStatus>()
const loading = ref(true)
const loadError = ref('')
const actionError = ref('')
const pending = ref<'toggle' | 'add' | 'remove'>()
const installing = ref(false)
const busy = computed(() => loading.value || !!pending.value || installing.value)
const draft = reactive<Omit<FirewallRuleInput, 'port'> & { port: string }>({ port: '', protocol: 'tcp', action: 'allow' })
const actions: Record<string, string> = { allow: '允许', deny: '拒绝', reject: '拒绝并通知来源' }

function ruleLabel(rule: FirewallRule) {
  return [rule.description, rule.protocol?.toUpperCase(), rule.action && actions[rule.action], rule.source && `来源 ${rule.source}`].filter(Boolean).join(' · ')
}

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    status.value = await serverFirewall.status()
  } catch (e) {
    status.value = undefined
    loadError.value = errorText(e, '无法读取防火墙状态')
  } finally {
    loading.value = false
  }
}
onMounted(load)

async function change(action: NonNullable<typeof pending.value>, send: () => Promise<{ ok: true }>, done: string) {
  if (busy.value || !status.value?.available) return
  pending.value = action
  actionError.value = ''
  try {
    await send()
    if (action === 'add') draft.port = ''
  } catch (e) {
    actionError.value = errorText(e, '操作失败，请重试')
  }
  await load()
  pending.value = undefined
  if (!actionError.value && !loadError.value) ElMessage.success(done)
}

function toggle() {
  const enabled = !status.value?.enabled
  return change('toggle', () => serverFirewall.setEnabled(enabled), enabled ? '防火墙已启用' : '防火墙已停用')
}

function addRule() {
  const port = Number(draft.port)
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    actionError.value = '请输入 1 到 65535 之间的端口号'
    return
  }
  return change('add', () => serverFirewall.addRule({ ...draft, port }), '规则已添加')
}

async function removeRule(rule: FirewallRule) {
  try {
    await ElMessageBox.confirm(`确定删除规则「${ruleLabel(rule)}」？`, '删除规则', {
      type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消', confirmButtonClass: 'el-button--danger',
    })
  } catch { return }
  await change('remove', () => serverFirewall.removeRule(rule.id), '规则已删除')
}
</script>

<template>
  <div class="page">
    <PageHeader title="防火墙">
      <el-button :loading="loading && !pending" :disabled="busy" @click="load"><AppIcon v-if="!loading" name="refresh"/>刷新</el-button>
    </PageHeader>
    <el-alert v-if="actionError" :title="actionError" type="error" :closable="false" show-icon/>
    <div v-if="!status" class="panel">
      <ListState :loading="loading" :error="loadError" @retry="load"/>
    </div>
    <template v-else>
      <section class="panel panel-b">
        <div class="setting-line">
          <div class="resource-heading">
            <span class="tile" :class="status.available && status.enabled ? 'ok' : 'idle'"><AppIcon name="firewall"/></span>
            <div>
              <h2>防火墙{{ !status.available ? '不可用' : status.enabled ? '已启用' : '未启用' }}</h2>
              <p v-if="status.panel_port" class="sub">面板端口 {{ status.panel_port }} / TCP</p>
            </div>
          </div>
          <span v-if="nodeID && status.available && !status.enabled" class="muted">请直接登录这台服务器的面板启用防火墙，以便核对访问端口。</span>
          <el-button v-else-if="status.available" :type="status.enabled ? 'default' : 'primary'" :loading="pending === 'toggle'" :disabled="busy" @click="toggle">
            {{ status.enabled ? '停用防火墙' : '启用防火墙' }}
          </el-button>
        </div>
        <ToolInstallNotice v-if="!status.available" v-model:installing="installing" feature="firewall" :missing="['ufw']" :disabled="busy" @installed="load"/>
        <p v-else-if="status.message" class="banner warn" role="status">{{ status.message }}</p>
      </section>
      <section v-if="status.available || status.rules.length" class="panel list-panel">
        <div class="panel-h">
          <h2>入站规则 <span class="tag">{{ status.rules.length }}</span></h2>
          <span v-if="status.available && !status.enabled" class="pill warn">启用防火墙后生效</span>
        </div>
        <el-form v-if="status.available && !status.message" :model="draft" :disabled="busy" label-position="top" class="panel-b firewall-form" novalidate @submit.prevent="addRule">
          <el-form-item label="端口" for="firewall-port">
            <el-input id="firewall-port" v-model="draft.port" type="number" min="1" max="65535" step="1" placeholder="1 – 65535" required/>
          </el-form-item>
          <el-form-item label="协议" for="firewall-protocol">
            <el-select id="firewall-protocol" v-model="draft.protocol">
              <el-option label="TCP" value="tcp"/><el-option label="UDP" value="udp"/>
            </el-select>
          </el-form-item>
          <el-form-item label="处理方式" for="firewall-action">
            <el-select id="firewall-action" v-model="draft.action">
              <el-option label="允许" value="allow"/><el-option label="拒绝" value="deny"/>
            </el-select>
          </el-form-item>
          <el-button type="primary" native-type="submit" :loading="pending === 'add'" :disabled="busy"><AppIcon v-if="pending !== 'add'" name="plus"/>添加规则</el-button>
        </el-form>
        <ListState :loading="false" error="" :empty="!status.rules.length" icon="firewall" :title="status.message ? '无法确认入站规则' : '暂无入站规则'">
          <div class="tbl-wrap" :aria-busy="busy">
            <table class="rtable" aria-label="入站规则">
              <thead><tr><th>端口 / 协议</th><th>规则</th><th>来源</th><th>处理方式</th><th>操作</th></tr></thead>
              <tbody>
                <tr v-for="rule in status.rules" :key="rule.id">
                  <td><strong>{{ rule.port || '—' }}</strong> <span v-if="rule.protocol" class="tag">{{ rule.protocol.toUpperCase() }}</span></td>
                  <td data-label="规则">{{ rule.description || '—' }}</td>
                  <td data-label="来源">{{ rule.source || '—' }}</td>
                  <td data-label="处理方式">
                    <div><span :class="['tag',!rule.action ? 'idle' : rule.action === 'allow' ? 'ok' : 'bad']">{{ actions[rule.action || ''] || '—' }}</span></div>
                  </td>
                  <td>
                    <div class="row-act">
                      <el-button v-if="status.available && rule.removable" type="danger" text size="small" :disabled="busy" :aria-label="'删除规则 ' + ruleLabel(rule)" @click="removeRule(rule)">删除</el-button>
                      <span v-else class="muted">仅可查看</span>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </ListState>
      </section>
    </template>
  </div>
</template>

<style scoped>
.banner { margin-top: 18px; }
.firewall-form { display: grid; grid-template-columns: 1.5fr 1fr 1fr auto; align-items: end; gap: 14px; }
.firewall-form .el-form-item { margin: 0; }
th:nth-child(2) { width: 32%; }
th:last-child { width: 110px; }
td strong { margin-right: 6px; }
@media (max-width: 980px) {
  tr { position: relative; }
  .row-act { position: absolute; right: 8px; top: 10px; }
  td:first-child { padding-right: 82px; }
}
@media (max-width: 640px) {
  .firewall-form { grid-template-columns: 1fr 1fr; }
}
</style>
