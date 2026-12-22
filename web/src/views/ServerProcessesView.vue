<script setup lang="ts">
import { computed, ref } from 'vue'
import { ElButton } from 'element-plus'
import ListState from '../components/ListState.vue'
import FilterField from '../components/FilterField.vue'
import AppIcon from '../components/AppIcon.vue'
import PageHeader from '../components/PageHeader.vue'
import { formatBytes, formatPercent, formatSampleTime } from '../format'
import { serverMonitor, type MonitorProcess } from '../server-monitor-api'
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
  return (processes.value?.processes ?? []).filter(item => item.name.toLowerCase().includes(term) || String(item.pid).includes(term)).sort((a: MonitorProcess, b: MonitorProcess) => {
    const left = a[key]
    const right = b[key]
    if (left === null) return right === null ? a.pid - b.pid : 1
    if (right === null) return -1
    return (left - right) * direction || a.pid - b.pid
  })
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
        <FilterField v-model="query" placeholder="搜索进程名或 PID"/>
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
                <td><strong>{{ item.name }}</strong></td><td class="mono">{{ item.pid }}</td>
                <td v-for="column in sortColumns" :key="column.key">{{ column.format(item[column.key]) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </ListState>
    </section>
  </div>
</template>

<style scoped>
@media (max-width:820px) { .table-scroll { max-height: calc(100dvh - 242px); min-height: 240px; } }
table { white-space: nowrap; }
th:not(:first-child), td:not(:first-child) { text-align: right; }
th { position: sticky; top: 0; z-index: 1; }
th button { font-weight: 550; padding-block: 6px; }
th[aria-sort]:not([aria-sort=none]) button, button:hover { color: var(--accent); }
th:first-child, td:first-child { position: sticky; left: 0; border-right: 1px solid var(--line); max-width: 30vw; overflow: hidden; text-overflow: ellipsis; }
th:first-child { z-index: 2; }
td:first-child { background: var(--surface); }
.descending { transform: rotate(180deg); }
td { padding-block: 11px; }
</style>
