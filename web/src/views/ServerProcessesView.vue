<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElButton, ElDialog } from 'element-plus'
import ListState from '../components/ListState.vue'
import FilterField from '../components/FilterField.vue'
import AppIcon from '../components/AppIcon.vue'
import PageHeader from '../components/PageHeader.vue'
import { errorText, formatBytes, formatPercent, formatSampleTime } from '../format'
import { serverMonitor, type MonitorProcess, type MonitorProcessDetails } from '../server-monitor-api'
import { useMonitorPoll } from '../useMonitorPoll'

const { data: processes, error: processError, loading: processesLoading, paused } = useMonitorPoll(serverMonitor.processes, '暂时无法读取进程用量')

const sortColumns = [
  { key: 'cpu_percent', label: 'CPU 使用率', format: formatPercent },
  { key: 'rss_bytes', label: '占用内存', format: formatMemory },
  { key: 'read_bps', label: '磁盘读取', format: formatRate },
  { key: 'write_bps', label: '磁盘写入', format: formatRate },
] as const
type SortKey = (typeof sortColumns)[number]['key']
const sortKey = ref<SortKey>('cpu_percent')
const descending = ref(true)

function formatMemory(value: number | null) {
  return value === null ? '暂不可用' : formatBytes(value)
}

function formatRate(value: number | null) {
  return value === null ? '暂不可用' : `${formatBytes(value)}/秒`
}

function sortBy(key: SortKey) {
  descending.value = sortKey.value === key ? !descending.value : true
  sortKey.value = key
}

const query = ref('')
const sortedProcesses = computed(() => {
  const key = sortKey.value
  const direction = descending.value ? -1 : 1
  const term = query.value.trim().toLowerCase()
  return (processes.value?.processes ?? []).filter(item =>
    item.name.toLowerCase().includes(term) || String(item.pid).includes(term) || item.executable.toLowerCase().includes(term),
  ).sort((a, b) => {
    const left = a[key]
    const right = b[key]
    if (left === null) return right === null ? a.pid - b.pid : 1
    if (right === null) return -1
    return (left - right) * direction || a.pid - b.pid
  })
})

const selected = ref<MonitorProcess>()
const details = ref<MonitorProcessDetails>()
const detailError = ref('')
watch(selected, async (item, _, onCleanup) => {
  details.value = undefined
  detailError.value = ''
  if (!item) return
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  try {
    details.value = await serverMonitor.processDetails(item, controller.signal)
  } catch (e) {
    if (!controller.signal.aborted) detailError.value = errorText(e, '无法读取进程详情')
  }
})
</script>

<template>
  <div class="page">
    <PageHeader title="实时进程">
      <span v-if="processes && !processError" :class="paused ? 'muted' : 'sample-time'">采样于 {{ formatSampleTime(processes.at) }}</span>
      <router-link class="link" to="/">概览<AppIcon name="arrow"/></router-link>
    </PageHeader>
    <section class="panel list-panel">
      <div class="panel-h">
        <FilterField v-model="query" placeholder="搜索进程名、PID 或程序路径"/>
        <div v-if="!processError && processes" class="inline">
          <span class="muted">{{ sortedProcesses.length }} 个进程 · {{ paused ? '已暂停' : '每 5 秒刷新' }}</span>
          <el-button size="small" @click="paused = !paused">
            <AppIcon :name="paused ? 'play' : 'pause'"/>{{ paused ? '继续刷新' : '暂停刷新' }}
          </el-button>
        </div>
      </div>
      <p v-if="processError" class="panel-b muted" role="alert">{{ processError }}，稍后自动重试。</p>
      <ListState v-else :loading="processesLoading" error="" :empty="!sortedProcesses.length" :title="query ? '没有匹配的进程' : '暂无进程数据'">
        <div class="table-scroll" tabindex="0" role="region" aria-label="进程用量">
          <table>
            <thead>
              <tr>
                <th>进程名</th><th>PID</th>
                <th v-for="column in sortColumns" :key="column.key" :aria-sort="sortKey === column.key ? descending ? 'descending' : 'ascending' : 'none'">
                  <button @click="sortBy(column.key)">{{ column.label }} <AppIcon :name="sortKey === column.key ? 'up' : 'sort'" :class="{ descending: sortKey === column.key && descending }"/></button>
                </th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="item in sortedProcesses" :key="item.pid">
                <td>
                  <button class="process-name" :title="item.executable || item.name" aria-haspopup="dialog" @click="selected = item">
                    {{ item.name || '查看详情' }}<AppIcon name="chevron"/>
                  </button>
                </td>
                <td class="mono">{{ item.pid }}</td>
                <td v-for="column in sortColumns" :key="column.key">{{ column.format(item[column.key]) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </ListState>
    </section>
  </div>
  <el-dialog :model-value="!!selected" title="进程详情" width="640px" append-to-body @update:model-value="selected = undefined">
    <template v-if="selected">
      <div class="identity"><b>{{ selected.name }}</b><span class="tag">PID {{ selected.pid }}</span></div>
      <p v-if="detailError" class="form-error" role="alert">{{ detailError }}</p>
      <p v-else-if="!details" class="muted" role="status">正在读取进程详情…</p>
      <template v-else>
        <dl class="kv">
          <dt>可执行文件</dt><dd class="mono">{{ details.executable || '暂不可用' }}</dd>
          <dt>工作目录</dt><dd class="mono">{{ details.directory || '暂不可用' }}</dd>
          <template v-if="details.argv?.length">
            <dt>启动命令</dt><dd class="mono">{{ details.argv[0] || '空字符串' }}</dd>
          </template>
        </dl>
        <h3>命令行参数</h3>
        <p v-if="!details.argv" class="muted">无法读取命令行</p>
        <p v-else-if="!details.argv.length" class="muted">该进程未提供命令行</p>
        <p v-else-if="details.argv.length === 1" class="muted">没有附加参数</p>
        <ol v-else>
          <li v-for="(arg, i) in details.argv.slice(1)" :key="i">
            <code v-if="arg">{{ arg }}</code><span v-else class="muted">空字符串</span>
          </li>
        </ol>
      </template>
    </template>
  </el-dialog>
</template>

<style scoped>
@media (max-width:820px) { .table-scroll { max-height: calc(100dvh - 242px); min-height: 240px; } }
table { white-space: nowrap; }
th:not(:first-child), td:not(:first-child) { text-align: right; }
th { position: sticky; top: 0; z-index: 1; }
th button { font-weight: 550; padding-block: 6px; }
th[aria-sort]:not([aria-sort=none]) button, button:hover { color: var(--accent); }
th:first-child, td:first-child { position: sticky; left: 0; border-right: 1px solid var(--line); max-width: max(140px,30vw); white-space: normal; }
th:first-child { z-index: 2; }
td:first-child { background: var(--surface); }
.descending { transform: rotate(180deg); }
td { padding-block: 11px; }
.process-name { text-align: left; color: var(--accent); font-weight: 600; overflow-wrap: anywhere; }
.process-name:hover { text-decoration: underline; }
.process-name .icon { width: 14px; margin-left: 4px; }
.identity { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; margin-bottom: 18px; font-size: 17px; }
.kv { gap: 12px 20px; }
h3 { margin: 22px 0 10px; font-size: 15px; }
ol { padding: 6px 14px 6px 42px; margin: 0; background: var(--wash); border-radius: 10px; }
li { padding: 6px 0; }
li::marker { color: var(--muted); font: 12px var(--mono); }
code, dd { white-space: pre-wrap; overflow-wrap: anywhere; }
code { font: 13px/1.65 var(--mono); }
</style>
