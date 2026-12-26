<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElButton } from 'element-plus'
import { request } from '../api'
import { confirmAction, useResource } from '../useResource'
import AppIcon from '../components/AppIcon.vue'
import PageHeader from '../components/PageHeader.vue'
import ListState from '../components/ListState.vue'
import FilterField from '../components/FilterField.vue'

interface Service { name: string; description: string; active: string; sub: string; enabled: string }
const { data, error, loading, reload, run, saving } = useResource(() => request<Service[]>('/server/services'))
const query = ref(String(useRoute().query.q || ''))
const filters = { all: '全部', active: '运行中', failed: '异常', enabled: '开机启动' }
const filter = ref<keyof typeof filters>('all')
const visible = computed(() => data.value?.filter(s =>
  (filter.value === 'all' || s.active === filter.value || (filter.value === 'enabled' && s.enabled === 'enabled')) &&
  (s.name + ' ' + s.description).toLowerCase().includes(query.value.trim().toLowerCase()),
) ?? [])
const actions = { start: '启动', restart: '重启', stop: '停止', enable: '开启开机启动', disable: '关闭开机启动' }
const state: Record<string,string> = { active: '运行中', failed: '异常', inactive: '未运行', activating: '启动中', deactivating: '停止中', reloading: '重载中' }
async function change(name: string, action: keyof typeof actions) {
  const label = actions[action]
  if (!await confirmAction(label, `服务 ${name} 将执行“${label}”。${action === 'stop' || action === 'restart' ? '依赖此服务的连接可能中断。' : ''}`, label)) return
  await run(() => request('/server/services/' + action, { method: 'POST', body: JSON.stringify({ name }) }), '服务设置已更新')
}
</script>

<template>
  <div class="page">
    <PageHeader title="系统服务"><el-button :loading="loading" @click="reload"><AppIcon v-if="!loading" name="refresh"/>刷新</el-button></PageHeader>
    <section class="panel list-panel">
      <div class="panel-h">
        <div class="segments"><button v-for="(label,key) in filters" :key="key" :aria-pressed="filter === key" @click="filter = key">{{ label }}</button></div>
        <FilterField v-model="query" placeholder="搜索服务名或描述"/>
      </div>
      <ListState :loading="loading" :error="error" :empty="!visible.length" title="没有匹配的服务" @retry="reload">
        <div class="tbl-wrap"><table class="rtable">
          <thead><tr><th>服务 · {{ visible.length }}</th><th>状态</th><th>开机启动</th><th>操作</th></tr></thead>
          <tbody><tr v-for="s in visible" :key="s.name">
            <td><strong>{{ s.name }}</strong><span class="sub">{{ s.description }}</span></td>
            <td data-label="状态"><div><span class="pill" :class="{ ok: s.active === 'active', bad: s.active === 'failed' }">{{ state[s.active] || s.active }}</span><span v-if="s.sub" class="sub">{{ s.sub }}</span></div></td>
            <td data-label="开机启动">
              <button v-if="['enabled','disabled'].includes(s.enabled)" class="link" :disabled="saving" @click="change(s.name, s.enabled === 'enabled' ? 'disable' : 'enable')">{{ s.enabled === 'enabled' ? '已开启' : '已关闭' }}<AppIcon name="edit"/></button>
              <span v-else class="muted">{{ s.enabled === 'static' ? '按需启动' : s.enabled || '—' }}</span>
            </td>
            <td><div class="row-act">
              <template v-if="!s.name.endsWith('@.service') && s.enabled !== 'masked'">
                <button v-if="s.active === 'active'" class="link" :disabled="saving" @click="change(s.name,'restart')">重启</button>
                <button class="link" :class="{ danger: s.active === 'active' }" :disabled="saving" @click="change(s.name,s.active === 'active' ? 'stop' : 'start')">{{ s.active === 'active' ? '停止' : '启动' }}</button>
              </template>
              <router-link class="link" :to="{ path: '/logs', query: { source: 'service', target: s.name } }">日志</router-link>
            </div></td>
          </tr></tbody>
        </table></div>
      </ListState>
    </section>
  </div>
</template>

<style scoped>
@media(min-width:981px) { th:first-child { width: 42%; } th:last-child { width: 180px; } }
</style>
