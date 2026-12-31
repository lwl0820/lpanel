<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef } from 'vue'
import { ElButton, ElOption, ElSelect } from 'element-plus'
import ListState from './ListState.vue'
import MonitorTrend from './MonitorTrend.vue'
import AppIcon from './AppIcon.vue'
import { errorText, formatTime, usagePercent } from '../format'
import { serverMonitor, type MonitorRange, type MonitorSample } from '../server-monitor-api'

const expanded = ref(false)
const presets = [1,6,24,168,720]
const initialHours = 1
const hours = ref<number | undefined>(initialHours)
const custom = ref(false)
const day = 86400
const retention = 30 * day
const now = () => Math.floor(Date.now() / 1000)
const latest = ref(now())
const range = ref<MonitorRange>({ from: latest.value - initialHours * 3600, to: latest.value })
let editingRange = false
let historyTimer: number
function dateInput(at: number) {
  const date = new Date(at * 1000)
  return `${formatTime(date.toISOString()).replace(' ', 'T')}:${String(date.getSeconds()).padStart(2, '0')}`
}
const fromInput = ref(dateInput(range.value.from))
const toInput = ref(dateInput(range.value.to))
const rangeError = ref('')
const historyError = ref('')
const historyOutdated = ref(false)
const historyLoading = ref(true)
const samples = shallowRef<MonitorSample[]>([])
const diskMount = ref<string>()
const loadWindows = [1, 5, 15]
const loadWindow = ref(0)
let historyRequest: AbortController | undefined

async function loadHistory(nextRange = range.value, background = false) {
  historyRequest?.abort()
  const request = new AbortController()
  historyRequest = request
  const previous = background ? samples.value : []
  const after = previous.at(-1)?.at
  const query = { from: after === undefined ? nextRange.from : Math.max(nextRange.from, after + 1), to: nextRange.to }
  if (!background) {
    range.value = nextRange
    samples.value = []
    historyLoading.value = true
    historyOutdated.value = false
    historyError.value = ''
  }
  try {
    const result = await serverMonitor.history(query, request.signal)
    if (request.signal.aborted) return
    samples.value = [...previous.filter(s => s.at >= nextRange.from), ...result.samples]
    range.value = nextRange
    historyOutdated.value = false
    historyError.value = ''
    if (background && !editingRange) {
      fromInput.value = dateInput(nextRange.from)
      toInput.value = dateInput(nextRange.to)
    }
  } catch (e) {
    if (request.signal.aborted) return
    if (background) historyOutdated.value = true
    else historyError.value = errorText(e, '暂时无法读取历史监控数据')
  } finally {
    if (historyRequest === request) {
      historyLoading.value = false
      historyRequest = undefined
    }
  }
}

function selectRange(count: number) {
  latest.value = now()
  const to = latest.value
  fromInput.value = dateInput(to - count * 3600)
  toInput.value = dateInput(to)
  rangeError.value = ''
  hours.value = count
  custom.value = false
  editingRange = false
  void loadHistory({ from: to - count * 3600, to })
}

function applyRange() {
  latest.value = now()
  const from = new Date(fromInput.value).getTime() / 1000
  const to = new Date(toInput.value).getTime() / 1000
  if (!Number.isInteger(from) || !Number.isInteger(to) || from >= to || to > latest.value || to - from > retention) {
    rangeError.value = '请选择最近 30 天内的时段，结束时间须晚于开始时间。'
    return
  }
  // 表单打开到提交期间，最早可查询的时间会随保留期限前移。
  const retainedFrom = Math.max(from, latest.value - retention)
  if (retainedFrom >= to) {
    rangeError.value = '这个时段已超过 30 天，请重新选择。'
    return
  }
  rangeError.value = ''
  hours.value = undefined
  editingRange = false
  fromInput.value = dateInput(retainedFrom)
  void loadHistory({ from: retainedFrom, to })
}

onMounted(() => {
  void loadHistory()
  historyTimer = window.setInterval(() => {
    if (hours.value === undefined || historyRequest) return
    const to = now()
    void loadHistory({ from: to - hours.value * 3600, to }, !historyError.value)
  }, 60_000)
})
onUnmounted(() => {
  window.clearInterval(historyTimer)
  historyRequest?.abort()
})

const diskMounts = computed(() => [...new Set(samples.value.flatMap(sample => sample.disks.map(disk => disk.mount)))].sort())
const selectedDisk = computed(() => diskMount.value !== undefined && diskMounts.value.includes(diskMount.value)
  ? diskMount.value
  : diskMounts.value[0])
const times = computed(() => samples.value.map(s => s.at))
const cpu = computed(() => ({ label: 'CPU', color: '--cpu', values: samples.value.map(s => s.cpu_percent) }))
const memory = computed(() => ({ label: '内存', color: '--ram', values: samples.value.map(s => usagePercent(s.memory_used_bytes, s.memory_total_bytes)) }))
const load = computed(() => ({ label: '平均负载', color: '--violet', values: samples.value.map(s => s.load_average?.[loadWindow.value] ?? null) }))
const disk = computed(() => ({
  label: '磁盘用量', color: '--disk', values: samples.value.map(s => {
    const volume = s.disks.find(d => d.mount === selectedDisk.value)
    return volume ? usagePercent(volume.used_bytes, volume.total_bytes) : null
  }),
}))
</script>

<template>
  <section class="history panel" :class="{ expanded }">
    <div class="history-head">
      <div class="inline">
        <h2>资源趋势</h2>
        <button class="link" :aria-expanded="expanded" @click="expanded = !expanded">
          <AppIcon name="monitor"/>{{ expanded ? '收起' : '全部指标' }}
        </button>
      </div>
      <div class="segments">
        <button v-for="n in presets" :key="n" :aria-pressed="hours === n && !custom" @click="selectRange(n)">{{ n <= 24 ? n + ' 小时' : n / 24 + ' 天' }}</button>
        <button :aria-pressed="custom" @click="custom = true">自定义</button>
      </div>
    </div>
    <form v-if="custom" class="range" @input="editingRange = true" @submit.prevent="applyRange">
      <label>开始时间<input v-model="fromInput" type="datetime-local" step="1" required></label>
      <label>结束时间<input v-model="toInput" type="datetime-local" step="1" required></label>
      <el-button native-type="submit" type="primary">查询</el-button>
      <p v-if="rangeError" class="form-error" role="alert">{{ rangeError }}</p>
    </form>
    <ListState :loading="historyLoading" :error="historyError" :empty="!times.length" title="此时段暂无采样" description="服务器每分钟记录一次用量，也可以切换到其他时段。" @retry="loadHistory()">
      <MonitorTrend v-if="!expanded" :range="range" :times="times" :series="[cpu,memory]"/>
      <div v-else class="graphs">
        <MonitorTrend :range="range" :times="times" :series="[cpu]"/>
        <MonitorTrend :range="range" :times="times" :series="[memory]"/>
        <MonitorTrend :range="range" :times="times" :series="[load]" raw>
          <el-select v-model="loadWindow" aria-label="负载统计周期" size="small">
            <el-option v-for="(minutes,i) in loadWindows" :key="minutes" :label="minutes + ' 分钟'" :value="i"/>
          </el-select>
        </MonitorTrend>
        <MonitorTrend v-if="selectedDisk !== undefined" :range="range" :times="times" :series="[disk]">
          <el-select :model-value="selectedDisk" aria-label="磁盘挂载点" size="small" @update:model-value="diskMount = $event">
            <el-option v-for="mount in diskMounts" :key="mount" :label="mount === '/' ? '系统盘 /' : mount" :value="mount"/>
          </el-select>
        </MonitorTrend>
      </div>
      <p v-if="historyOutdated" class="hint" role="status">历史数据暂时无法更新，仍显示上次查询结果。</p>
    </ListState>
  </section>
</template>

<style scoped>
.history { padding: 12px var(--pad); display: flex; flex-direction: column; }
.history-head, .range { display: flex; gap: 12px; flex-wrap: wrap; align-items: center; margin-bottom: 6px; }
.history > :deep(.trend) { flex: 1; min-height: 200px; }
.history-head { justify-content: space-between; }
.history-head .link { font-size: 13px; min-height: 34px; }
.segments button { padding-inline: 8px; }
@media (max-width: 540px) {
  .segments { flex-wrap: nowrap; overflow-x: auto; width: 100%; white-space: nowrap; }
  .segments button { padding: 6px 7px; font-size: 12px; flex: 1; }
}
.range { align-items: end; padding: 12px; border-radius: 12px; background: var(--wash); }
.range label { font-size: 13px; min-width: 0; }
.range input { display: block; margin-top: 5px; }
.graphs {
  flex: 1 0 auto; display: grid; grid-template-columns: repeat(2,minmax(0,1fr));
  grid-auto-rows: minmax(200px,1fr); gap: 20px 32px;
}
.graphs > :last-child:nth-child(odd) { grid-column: 1 / -1; }
@media(max-width:900px) {
  .graphs { grid-template-columns: 1fr; }
}
</style>
