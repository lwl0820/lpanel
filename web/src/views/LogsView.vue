<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElButton, ElInput, ElOption, ElSelect, ElSwitch } from 'element-plus'
import { request } from '../api'
import { errorText, formatUnix } from '../format'
import type { DockerContainer } from '../nodes-api'
import { useMonitorPoll } from '../useMonitorPoll'
import AppIcon from '../components/AppIcon.vue'
import PageHeader from '../components/PageHeader.vue'

interface Entry { id: number; created_at: number; username: string; ip: string; action: string; success: number }
interface Logs { items?: Entry[]; text?: string }
const sources = { operation: '面板操作', login: '登录记录', system: '系统日志', service: '系统服务', nginx: '网站访问', access: 'Nginx 访问', error: 'Nginx 错误', container: '容器日志' }
const props = defineProps<{ docked?: boolean }>()
const route = useRoute()
const source = ref(props.docked ? 'system' : String(route.query.source || 'operation'))
const target = ref(props.docked ? '' : String(route.query.target || ''))
const targets = ref<{ value: string; label: string }[]>([])
const targetError = ref('')
const query = ref('')
const keyword = ref('')
const pages = ref<number[]>([])
const auto = ref(false)
const audit = computed(() => ['operation', 'login'].includes(source.value))
const choose = computed(() => ['service', 'container'].includes(source.value))
const { data, error, loading, refresh, paused } = useMonitorPoll<Logs>(signal => {
  if (choose.value && !target.value) return Promise.resolve({})
  const params = new window.URLSearchParams({ source: source.value, target: target.value, q: keyword.value, before: String(pages.value.at(-1) ?? 0) })
  return request('/server/logs?' + params, { signal })
}, '读取日志失败')
watch([loading, auto], () => { paused.value = !loading.value && !auto.value })
function load() {
  data.value = undefined
  error.value = ''
  paused.value = false
  refresh()
}
function search() {
  pages.value = []
  keyword.value = query.value.trim()
  load()
}
async function options() {
  targets.value = []
  targetError.value = ''
  if (!choose.value) return
  const current = source.value
  try {
    const items = current === 'service'
      ? (await request<{ name: string }[]>('/server/services')).map(s => ({ label: s.name, value: s.name }))
      : (await request<DockerContainer[]>('/server/containers')).map(c => ({ label: c.Names, value: c.ID }))
    if (current !== source.value) return
    targets.value = items
    if (!target.value) { target.value = items[0]?.value ?? ''; search() }
  } catch (e) { targetError.value = errorText(e, '读取列表失败') }
}
onMounted(options)
function switchSource() {
  target.value = ''
  query.value = ''
  search()
  void options()
}
function page(before?: number) {
  if (before) pages.value.push(before)
  else pages.value.pop()
  load()
}
</script>

<template>
  <div class="page">
    <PageHeader title="日志中心">
      <span class="inline">自动刷新 <el-switch v-model="auto" aria-label="自动刷新"/></span>
      <el-button :loading="loading" @click="load"><AppIcon v-if="!loading" name="refresh"/>刷新</el-button>
    </PageHeader>
    <section class="panel list-panel">
      <div class="panel-h">
        <div class="list-tools">
          <el-select v-model="source" aria-label="日志来源" @change="switchSource">
            <el-option v-for="(name,key) in sources" :key="key" :label="name" :value="key"/>
          </el-select>
          <el-select v-if="choose" v-model="target" filterable class="target" aria-label="选择服务或容器" @change="search">
            <el-option v-for="i in targets" :key="i.value" :value="i.value" :label="i.label"/>
          </el-select>
        </div>
        <form class="inline" @submit.prevent="search">
          <el-input v-model="query" clearable :placeholder="audit ? '账号、IP 或操作' : '筛选最近 500 行'" @clear="search"/>
          <el-button native-type="submit">搜索</el-button>
        </form>
      </div>
      <p v-if="targetError || error" role="alert" class="panel-b danger">{{ targetError || error }}</p>
      <p v-else-if="loading && !data" class="panel-b muted">正在读取日志…</p>
      <template v-else-if="audit && data?.items">
        <div class="tbl-wrap"><table class="rtable">
          <thead><tr><th>时间</th><th>账号与地址</th><th>{{ source === 'login' ? '登录情况' : '操作' }}</th><th>结果</th></tr></thead>
          <tbody><tr v-for="entry in data.items" :key="entry.id">
            <td>{{ formatUnix(entry.created_at) }}</td>
            <td data-label="账号与地址"><div>{{ entry.username || '—' }}<span class="sub">{{ entry.ip }}</span></div></td>
            <td :data-label="source === 'login' ? '登录情况' : '操作'">
              <details v-if="entry.action.includes('\n')">
                <summary>{{ entry.action.split('\n')[0] }}</summary>
                <span class="sub mono">{{ entry.action.slice(entry.action.indexOf('\n') + 1) }}</span>
              </details>
              <span v-else>{{ entry.action }}</span>
            </td>
            <td><div class="row-act"><span class="pill" :class="entry.success ? 'ok' : 'warn'">{{ entry.success ? '成功' : entry.action === '等待两步验证' ? '待验证' : '失败' }}</span></div></td>
          </tr></tbody>
        </table></div>
        <p v-if="!data.items.length" class="panel-b muted">没有匹配的记录</p>
        <div v-if="pages.length || data.items.length === 100" class="panel-f">
          <el-button :disabled="!pages.length" @click="page()">上一页</el-button>
          <span>第 {{ pages.length + 1 }} 页</span>
          <el-button :disabled="data.items.length < 100" @click="page(data.items.at(-1)?.id)">下一页</el-button>
        </div>
      </template>
      <pre v-else-if="data?.text" class="log-output">{{ data.text }}</pre>
      <p v-else class="panel-b muted">暂无匹配日志</p>
    </section>
  </div>
</template>

<style scoped>
.el-select { width: 150px; }
.el-select.target { width: min(260px,100%); }
.el-input { width: auto; min-width: 0; flex: 1; }
form { flex-wrap: nowrap; max-width: 100%; }
details { min-width: 0; overflow-wrap: anywhere; }
summary { cursor: pointer; }
summary::marker { color: var(--muted); }
summary:hover, details[open] summary { color: var(--accent); }
@media(min-width:981px) { th:first-child { width: 172px; } th:nth-child(2) { width: 21%; } th:last-child { width: 104px; } }
@media(max-width:580px) { .list-tools, form, .el-select, .el-select.target { width: 100%; } }
</style>
