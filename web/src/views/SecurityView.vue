<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElMessage, ElOption, ElSelect } from 'element-plus'
import { hubRequest, nodeID, readOnly, type User } from '../api'
import { errorText, formatUnix } from '../format'
import { confirmAction, useResource } from '../useResource'
import AppIcon from '../components/AppIcon.vue'
import PageHeader from '../components/PageHeader.vue'

interface Member extends User { id: number; totp: number }
interface Security {
  user: Member
  ip: string
  totp: boolean
  allowlist?: string
  users?: Member[]
  sessions: { id: string; username: string; current: number; ip: string; agent: string; created_at: number; expires_at: number }[]
  logins: { username: string; ip: string; action: string; success: number; created_at: number }[]
}
const { data, error, loading, reload, saving, run } = useResource(() => hubRequest<Security>('/security/me'))
const tabs = computed(() => readOnly.value ? ['登录安全', '登录记录'] : ['登录安全', '账号权限', '访问限制', '登录记录'])
const tab = ref('登录安全')
const list = ref('')
watch(data, value => { list.value = value?.allowlist || '' })
const roleNames = { viewer: '只读', admin: '管理员' }
const member = ref({ id: 0, username: '', password: '', role: 'viewer' as User['role'] })
const edit = ref(false)
function openMember(m?: Member) {
  member.value = { id: m?.id ?? 0, username: m?.username ?? '', role: m?.role ?? 'viewer', password: '' }
  edit.value = true
}
async function saveMember() {
  const { id, username, password, role } = member.value
  if (await run(() => hubRequest(id ? '/security/users/' + id : '/security/users', {
    method: id ? 'PUT' : 'POST', body: JSON.stringify({ username, password, role }),
  }), '已保存账号')) edit.value = false
}
async function remove(m: Member) {
  if (await confirmAction('删除账号', `确定删除「${m.username}」并注销该账号的所有会话？`, '删除')) {
    await run(() => hubRequest('/security/users/' + m.id, { method: 'DELETE' }), '已删除账号')
  }
}
async function revoke(id: string) {
  await run(() => hubRequest('/security/sessions/' + id, { method: 'DELETE' }), '会话已注销')
}
async function saveAccess() {
  if (list.value.trim() && !await confirmAction('限制访问 IP', `当前 IP 为 ${data.value?.ip}。仅允许列表中的地址登录和使用面板，保存后立即生效。`, '保存')) return
  await run(async () => {
    const result = await hubRequest<{ allowed: boolean }>('/security/access', { method: 'PUT', body: JSON.stringify({ allowlist: list.value }) })
    if (!result.allowed) window.location.reload()
  }, '访问限制已保存')
}
const setup = ref<{ qr: string; secret: string }>()
const code = ref('')
const otp = ref(false)
async function openTOTP() {
  code.value = ''
  setup.value = undefined
  try {
    if (!data.value?.totp) setup.value = await hubRequest('/security/totp/setup', { method: 'POST' })
    otp.value = true
  } catch (e) { ElMessage.error(errorText(e, '创建验证密钥失败')) }
}
async function saveTOTP() {
  if (await run(() => hubRequest('/security/totp', {
    method: 'PUT', body: JSON.stringify({ secret: setup.value?.secret ?? '', code: code.value.trim() }),
  }), setup.value ? '已启用两步验证' : '已关闭两步验证')) otp.value = false
}
</script>

<template>
  <div class="page">
    <PageHeader title="安全中心" :description="nodeID ? '这里管理主面板的登录账号和访问权限。' : undefined">
      <el-button :loading="loading" @click="reload"><AppIcon v-if="!loading" name="refresh"/>刷新</el-button>
    </PageHeader>
    <p v-if="error" class="banner bad" role="alert">{{ error }}</p>
    <template v-if="data">
      <div><div class="segments"><button v-for="t in tabs" :key="t" :aria-pressed="tab === t" @click="tab = t">{{ t }}</button></div></div>
      <template v-if="tab === '登录安全'">
        <section class="panel panel-h">
          <div><h2><AppIcon name="key"/>两步验证 <span class="pill" :class="{ ok: data.totp }">{{ data.totp ? '已启用' : '未启用' }}</span></h2>
            <p class="hint">账号 {{ data.user.username }} 登录时使用密码和验证器中的动态码。</p></div>
          <el-button :type="data.totp ? 'default' : 'primary'" @click="openTOTP">{{ data.totp ? '关闭两步验证' : '启用两步验证' }}</el-button>
        </section>
        <section class="panel">
          <div class="panel-h"><h2><AppIcon name="user"/>在线会话 <span class="tag">{{ data.sessions.length }}</span></h2><span class="muted">当前 IP {{ data.ip }}</span></div>
          <div class="tbl-wrap"><table class="rtable">
            <thead><tr><th>账号与地址</th><th>浏览器</th><th>登录时间</th><th>操作</th></tr></thead>
            <tbody><tr v-for="s in data.sessions" :key="s.id">
              <td><strong>{{ s.username }}</strong><span class="sub">{{ s.ip || '—' }}</span></td>
              <td data-label="浏览器"><span class="agent" :title="s.agent">{{ s.agent || '—' }}</span></td>
              <td data-label="登录时间">{{ formatUnix(s.created_at) }}<span class="sub">{{ formatUnix(s.expires_at) }} 到期</span></td>
              <td><div class="row-act"><span v-if="s.current" class="tag ok">当前会话</span><button v-else class="link danger" :disabled="saving" @click="revoke(s.id)">注销</button></div></td>
            </tr></tbody>
          </table></div>
        </section>
      </template>
      <section v-else-if="tab === '账号权限'" class="panel">
        <div class="panel-h"><h2>面板账号</h2><el-button type="primary" @click="openMember()"><AppIcon name="plus"/>添加账号</el-button></div>
        <div class="tbl-wrap"><table class="rtable">
          <thead><tr><th>账号</th><th>权限</th><th>两步验证</th><th>操作</th></tr></thead>
          <tbody><tr v-for="m in data.users" :key="m.id">
            <td>{{ m.username }} <span v-if="!m.id" class="tag">初始管理员</span></td>
            <td data-label="权限">{{ roleNames[m.role] }}</td>
            <td data-label="两步验证">{{ m.totp ? '已启用' : '未启用' }}</td>
            <td><div v-if="m.id && m.id !== data.user.id" class="row-act"><button class="link" @click="openMember(m)">编辑</button><button class="link danger" :disabled="saving" @click="remove(m)">删除</button></div>
              <div v-else class="row-act muted">{{ m.id === data.user.id ? '当前账号' : '—' }}</div></td>
          </tr></tbody>
        </table></div>
      </section>
      <section v-else-if="tab === '访问限制'" class="panel">
        <div class="panel-h"><h2>允许访问的 IP</h2><span class="muted">当前 IP {{ data.ip }}</span></div>
        <div class="panel-b limits">
          <p>每行填写一个 IP 或网段，留空允许所有地址。限制适用于面板登录和已登录会话，节点连接不受影响。</p>
          <el-input v-model="list" type="textarea" :rows="6" aria-label="允许访问的 IP" placeholder="例如 192.0.2.1 或 2001:db8::/48"/>
          <div class="actions"><el-button type="primary" :loading="saving" @click="saveAccess">保存访问限制</el-button>
            <button class="link" @click="list = [list.trim(), data.ip].filter(Boolean).join('\n')">加入当前 IP</button></div>
          <p class="hint">如无法登录，可在服务器上运行 <code>sudo lpanel manage unlock</code> 清除访问限制和初始管理员的两步验证，并注销所有会话。</p>
        </div>
      </section>
      <section v-else class="panel">
        <div class="panel-h"><h2>最近登录</h2><router-link v-if="!readOnly && !nodeID" to="/logs?source=login" class="link">查看全部<AppIcon name="arrow"/></router-link></div>
        <div class="tbl-wrap"><table class="rtable">
          <thead><tr><th>账号</th><th>地址</th><th>时间</th><th>结果</th></tr></thead>
          <tbody><tr v-for="(l,i) in data.logins" :key="i">
            <td>{{ l.username }}</td><td data-label="地址">{{ l.ip }}</td><td data-label="时间">{{ formatUnix(l.created_at) }}</td>
            <td><div class="row-act"><span class="pill" :class="l.success ? 'ok' : 'warn'">{{ l.action }}</span></div></td>
          </tr></tbody>
        </table></div>
      </section>
    </template>
    <el-dialog v-model="edit" :title="member.id ? '编辑账号' : '添加账号'" width="430px" @closed="member.password = ''">
      <el-form label-position="top" @submit.prevent="saveMember">
        <el-form-item label="账号" required><el-input v-model="member.username"/></el-form-item>
        <el-form-item label="密码" :required="!member.id"><el-input v-model="member.password" type="password" show-password autocomplete="new-password" :placeholder="member.id ? '留空保留当前密码' : '8 至 72 字节'"/></el-form-item>
        <el-form-item label="权限"><el-select v-model="member.role"><el-option v-for="(name,role) in roleNames" :key="role" :label="name" :value="role"/></el-select>
          <p class="hint">{{ member.role === 'viewer' ? '可查看资源清单、监控和统计，管理自己的登录安全。' : '可管理所有服务器和账号，并能直接使用服务器终端。' }}</p>
        </el-form-item>
        <p v-if="member.id" class="hint">保存后该账号需重新登录。</p>
        <el-button native-type="submit" type="primary" :loading="saving">保存账号</el-button>
      </el-form>
    </el-dialog>
    <el-dialog v-model="otp" :title="setup ? '启用两步验证' : '关闭两步验证'" width="420px" @closed="setup = undefined; code = ''">
      <el-form label-position="top" @submit.prevent="saveTOTP">
        <template v-if="setup">
          <p>在验证器中扫描二维码或手动输入密钥。</p>
          <img :src="setup.qr" alt="验证器绑定二维码"/>
          <code>{{ setup.secret }}</code>
        </template>
        <el-form-item label="验证器中的 6 位动态码"><el-input v-model="code" inputmode="numeric" autocomplete="one-time-code" maxlength="6"/></el-form-item>
        <p class="hint">保存后会注销此账号的其他会话。</p>
        <el-button type="primary" native-type="submit" :loading="saving">{{ setup ? '验证并启用' : '验证并关闭' }}</el-button>
      </el-form>
    </el-dialog>
  </div>
</template>

<style scoped>
.limits { max-width: 700px; display: grid; gap: 16px; }
.agent { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; font-size: 13px; }
img { display: block; width: min(210px,100%); margin: 8px auto; }
.el-form code { display: block; text-align: center; margin-bottom: 18px; overflow-wrap: anywhere; }
.el-form > .hint { margin-bottom: 14px; }
</style>
