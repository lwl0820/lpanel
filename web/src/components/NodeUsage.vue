<script setup lang="ts">
import { computed } from 'vue'
import { formatBytes, formatPercent, usagePercent } from '../format'
import type { MonitorSummary } from '../server-monitor-api'

const props = defineProps<{ summary: MonitorSummary | null }>()
const metrics = computed(() => {
  const s = props.summary
  if (!s) return []
  const disk = s.root_disk
  const capacity = (used: number, total: number) => `${formatBytes(used)} / ${formatBytes(total)}`
  return [
    { label: 'CPU', color: 'var(--cpu)', value: s.cpu_percent, detail: s.cpu_model },
    { label: '内存', color: 'var(--ram)', value: usagePercent(s.memory_used_bytes, s.memory_total_bytes), detail: capacity(s.memory_used_bytes, s.memory_total_bytes) },
    { label: '系统盘', color: 'var(--disk)', value: disk && usagePercent(disk.used_bytes, disk.total_bytes), detail: disk ? capacity(disk.used_bytes, disk.total_bytes) : '' },
  ]
})
</script>

<template>
  <div v-if="summary" class="usage">
    <div v-for="m in metrics" :key="m.label" :title="m.detail">
      <p>{{ m.label }} <strong>{{ m.value === null ? '—' : formatPercent(m.value) }}</strong></p>
      <div aria-hidden="true" class="track"><div :style="{ width: (m.value ?? 0) + '%', background: m.color }"/></div>
    </div>
  </div>
  <span v-else class="muted">暂无采样</span>
</template>

<style scoped>
.usage { display: grid; grid-template-columns: repeat(3,minmax(0,1fr)); align-items: center; gap: clamp(12px,1.6vw,30px); }
p { display: flex; align-items: baseline; flex-wrap: wrap; justify-content: space-between; gap: 0 4px; font-size: 12px; color: var(--muted); }
strong { font-size: 13px; white-space: nowrap; }
.track { margin-top: 6px; height: 5px; background: var(--soft); border-radius: 4px; overflow: hidden; }
.track div { height: 100%; border-radius: inherit; transition: width .3s; }
@media(min-width:981px) and (max-width:1300px), (max-width:390px) {
  p { display: grid; }
}
</style>
