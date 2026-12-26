<script setup lang="ts">
import { ref, watch } from 'vue'
import { ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElOption, ElSelect, ElSwitch } from 'element-plus'
import { nodeID, request } from '../api'
import { formatUnix } from '../format'
import { confirmAction, useResource } from '../useResource'
import AppIcon from '../components/AppIcon.vue'
import PageHeader from '../components/PageHeader.vue'

interface Policy {
  enabled: boolean; remote: boolean; offline: boolean; programs: boolean; sites: boolean
  cpu: number; memory: number; disk: number; traffic: number; expiry: number; urls: string
}
const channels = { webhook: 'Webhook', telegram: 'Telegram', email: '邮件' }
interface Channel {
  id: string; name: string; kind: keyof typeof channels; enabled: boolean; secret?: string; url: string; recipient: string
  user: string; host: string; port: number; from: string; encryption: string
}
interface Alerts {
  policy: Policy
  channels: Channel[]
  active: { key: string; since: number; message: string }[]
  events: { id: number; at: number; phase: string; message: string; delivery: string }[]
}
const { data, loading, error, saving, reload, run } = useResource(() => request<Alerts>('/server/alerts'))
const tab = ref('当前告警')
const policy = ref<Policy>()
const limits = { cpu: 'CPU 使用率（%）', memory: '内存使用率（%）', disk: '系统盘使用率（%）', traffic: '月流量（GiB）', expiry: '证书到期前（天）' }
watch(data, d => { if (d) policy.value = { ...d.policy } })
const empty = (): Channel => ({ id: '', name: '', kind: 'webhook', enabled: true, url: '', secret: '', recipient: '', user: '', host: '', port: 465, from: '', encryption: 'tls' })
const form = ref(empty())
const editing = ref(false)
function edit(channel?: Channel) {
  form.value = channel ? { ...channel, secret: '' } : empty()
  editing.value = true
}
async function save() {
  await run(() => request('/server/alerts', { method: 'PUT', body: JSON.stringify(policy.value) }), '告警规则已保存')
}
async function saveChannel() {
  const c = form.value
  if (await run(() => request('/server/channels' + (c.id ? '/' + c.id : ''), {
    method: c.id ? 'PUT' : 'POST', body: JSON.stringify(c),
  }), '通知渠道已保存')) editing.value = false
}
async function remove(c: Channel) {
  if (await confirmAction('删除通知渠道', `确定移除「${c.name}」？后续告警将停止向这个渠道发送。`, '删除')) {
    await run(() => request('/server/channels/' + c.id, { method: 'DELETE' }), '渠道已删除')
  }
}
async function test(c: Channel) {
  await run(() => request('/server/channels/' + c.id + '/test', { method: 'POST' }), '测试通知已发送')
}
async function check() {
  if (await run(() => request('/server/alerts/check', { method: 'POST' }), '检查完成')) tab.value = '当前告警'
}
</script>
<template>
  <div class="page">
    <PageHeader title="监控告警" :description="data?.policy.enabled ? '每分钟检查一次，首次异常和恢复时通知。' : '定时检查已关闭，手动检查只记录结果。'">
      <el-button :loading="loading" @click="reload"><AppIcon v-if="!loading" name="refresh"/>刷新</el-button>
      <el-button type="primary" :loading="saving" @click="check">立即检查</el-button>
    </PageHeader>
    <p v-if="error" class="banner bad">{{ error }}</p>
    <template v-if="data && policy">
      <div><div class="segments"><button v-for="name in ['当前告警','告警规则','通知渠道','告警历史']" :key="name" :aria-pressed="tab === name" @click="tab = name">{{ name }}</button></div></div>
      <section v-if="tab === '当前告警'" class="panel">
        <div class="panel-h"><h2>尚未恢复 <span class="tag" :class="{ bad: data.active.length }">{{ data.active.length }}</span></h2>
          <button class="link" @click="tab = '告警规则'">配置规则<AppIcon name="arrow"/></button></div>
        <div v-if="!data.active.length" class="state"><AppIcon :name="data.policy.enabled ? 'check' : 'clock'"/><h3>{{ data.policy.enabled ? '当前没有告警' : '尚未开启定时检查' }}</h3>
          <p v-if="!data.policy.enabled">在告警规则中选择检查项并启用。</p></div>
        <div v-for="a in data.active" :key="a.key" class="entry">
          <span class="pill bad">异常</span><p>{{ a.message }}</p><time>{{ formatUnix(a.since) }} 起</time>
        </div>
      </section>
      <section v-else-if="tab === '告警规则'" class="panel">
        <div class="panel-h"><h2>定时检查</h2><el-switch v-model="policy.enabled" active-text="启用" aria-label="定时检查"/></div>
        <el-form class="panel-b" label-position="top" @submit.prevent="save">
          <div class="switches">
            <el-switch v-if="!nodeID" v-model="policy.remote" active-text="同时检查在线从节点"/>
            <el-switch v-if="!nodeID" v-model="policy.offline" active-text="节点离线"/>
            <el-switch v-model="policy.programs" active-text="托管程序停止或异常"/>
            <el-switch v-model="policy.sites" active-text="检查所有已绑定网站"/>
          </div>
          <p class="hint">值为 0 时关闭该项。流量按每台服务器当月上传与下载总量计算。</p>
          <div class="limits">
            <el-form-item v-for="(label,k) in limits" :key="k" :label="label"><el-input v-model.number="policy[k]" type="number" min="0" :step="k === 'expiry' ? '1' : 'any'"/></el-form-item>
          </div>
          <el-form-item label="额外检查的网址"><el-input v-model="policy.urls" type="textarea" :rows="3" placeholder="每行一个网址，例如 https://example.org/health"/>
            <p class="hint">连接失败、10 秒内无响应或返回 4xx、5xx 时告警。</p></el-form-item>
          <div class="actions"><el-button type="primary" native-type="submit" :loading="saving">保存规则</el-button>
            <button v-if="!data.channels.some(c => c.enabled)" type="button" class="link" @click="tab = '通知渠道'">尚无启用的通知渠道，前往配置</button></div>
        </el-form>
      </section>
      <section v-else-if="tab === '通知渠道'" class="panel">
        <div class="panel-h"><h2>通知渠道</h2><el-button type="primary" @click="edit()"><AppIcon name="plus"/>添加渠道</el-button></div>
        <div v-if="!data?.channels.length" class="state"><h3>尚未添加渠道</h3><p>可通过 Telegram、邮件或 Webhook 接收通知。</p></div>
        <div v-for="c in data?.channels" :key="c.id" class="entry">
          <span class="pill" :class="{ ok: c.enabled }">{{ c.enabled ? '启用' : '停用' }}</span>
          <p><strong>{{ c.name }}</strong><span class="sub">{{ channels[c.kind] }} {{ c.recipient }}</span></p>
          <div class="row-act"><button class="link" :disabled="saving" @click="test(c)">发送测试</button><button class="link" @click="edit(c)">编辑</button><button class="link danger" @click="remove(c)">删除</button></div>
        </div>
      </section>
      <section v-else class="panel">
        <div class="panel-h"><h2>最近 100 条事件</h2></div>
        <div v-if="!data?.events.length" class="state">暂无告警历史</div>
        <div v-for="e in data?.events" :key="e.id" class="entry">
          <span class="pill" :class="e.phase === '恢复' ? 'ok' : 'bad'">{{ e.phase }}</span>
          <p>{{ e.message }}<span class="sub delivery">{{ e.delivery }}</span></p><time>{{ formatUnix(e.at) }}</time>
        </div>
      </section>
    </template>
    <el-dialog v-model="editing" width="495px" :title="form.id ? '编辑通知渠道' : '添加通知渠道'" :close-on-click-modal="false" @closed="form = empty()">
      <el-form label-position="top" @submit.prevent="saveChannel">
        <el-form-item label="名称" required><el-input v-model="form.name"/></el-form-item>
        <el-form-item label="渠道"><el-select v-model="form.kind" :disabled="!!form.id"><el-option v-for="(name,key) in channels" :key="key" :value="key" :label="name"/></el-select></el-form-item>
        <el-form-item v-if="form.kind === 'webhook'" label="Webhook 地址"><el-input v-model="form.url" placeholder="https://"/>
          <p class="hint">以 POST 发送 JSON，包含 title、message 和 time。</p></el-form-item>
        <template v-if="form.kind === 'email'">
          <div class="smtp">
            <el-form-item label="SMTP 服务器"><el-input v-model="form.host"/></el-form-item>
            <el-form-item label="端口"><el-input v-model.number="form.port" type="number"/></el-form-item>
          </div>
          <el-form-item label="连接方式"><el-select v-model="form.encryption">
            <el-option value="tls" label="TLS"/><el-option value="starttls" label="STARTTLS"/><el-option value="none" label="无加密"/>
          </el-select></el-form-item>
          <el-form-item label="登录账号"><el-input v-model="form.user"/></el-form-item>
          <el-form-item label="发件人"><el-input v-model="form.from" placeholder="默认使用登录账号"/></el-form-item>
        </template>
        <template v-if="form.kind !== 'webhook'">
          <el-form-item :label="form.kind === 'email' ? '授权码或密码' : '机器人令牌'"><el-input v-model="form.secret" type="password" autocomplete="new-password" :placeholder="form.id ? '留空保留已保存的值' : ''"/></el-form-item>
          <el-form-item :label="form.kind === 'email' ? '收件人（多个地址用逗号分隔）' : '会话 ID'"><el-input v-model="form.recipient"/></el-form-item>
        </template>
        <div class="actions">
          <el-switch v-model="form.enabled" active-text="接收通知"/>
          <el-button type="primary" native-type="submit" :loading="saving">保存渠道</el-button>
        </div>
      </el-form>
    </el-dialog>
  </div>
</template>

<style scoped>
.entry { display: flex; flex-wrap: wrap; align-items: center; gap: 14px; padding: 18px var(--pad); }
.entry + .entry { border-top: 1px solid var(--line); }
.entry p { flex: 1 1 195px; overflow-wrap: anywhere; }
time { font-size: 13px; color: var(--muted); }
.delivery { white-space: pre-wrap; }
.switches { display: flex; flex-wrap: wrap; gap: 8px 24px; margin-bottom: 15px; }
.limits { margin-top: 15px; display: grid; grid-template-columns: repeat(auto-fit,minmax(158px,1fr)); gap: 0 16px; }
.smtp { display: grid; grid-template-columns: minmax(0,1fr) 110px; gap: 12px; }
</style>
