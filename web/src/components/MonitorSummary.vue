<script setup lang="ts">
import { computed } from 'vue'
import { formatBytes, formatPercent, usagePercent } from '../format'
import type { MonitorSummary } from '../server-monitor-api'
import AppIcon from './AppIcon.vue'

const props = defineProps<{ data?: MonitorSummary; error: string }>()
const cards = computed(() => {
  const d = props.data
  if (!d) return []
  const capacity = (used: number, total: number) => `${formatBytes(used)} / ${formatBytes(total)}`
  return [
    {
      icon: 'cpu', label: 'CPU 使用率', color: 'var(--cpu)', value: d.cpu_percent,
      detail: [d.cpu_core_count ? d.cpu_core_count + ' 核' : '', d.cpu_logical_count ? d.cpu_logical_count + ' 线程' : ''].filter(Boolean).join(' · ') || '核心数未知',
    },
    {
      icon: 'memory', label: '内存使用率', color: 'var(--ram)', value: usagePercent(d.memory_used_bytes, d.memory_total_bytes),
      detail: capacity(d.memory_used_bytes, d.memory_total_bytes),
    },
    {
      icon: 'disk', label: '系统盘使用率', color: 'var(--disk)',
      value: d.root_disk && usagePercent(d.root_disk.used_bytes, d.root_disk.total_bytes),
      detail: d.root_disk ? capacity(d.root_disk.used_bytes, d.root_disk.total_bytes) : '根目录 /',
    },
  ] as const
})
</script>

<template>
  <div v-if="error" class="banner bad" role="status"><AppIcon name="alert"/>{{ error }}</div>
  <div v-else-if="!data" class="panel panel-b muted" role="status">正在读取服务器用量…</div>
  <div v-else class="metrics">
    <section v-for="card in cards" :key="card.icon" class="panel metric" :style="{ '--meter': card.color }">
      <div>
        <h2>{{ card.label }}</h2>
        <strong v-if="card.value !== null">{{ formatPercent(card.value).slice(0,-1) }}<small>%</small></strong>
        <strong v-else class="unknown">{{ card.icon === 'cpu' ? '采样中' : '暂不可用' }}</strong>
        <p>{{ card.detail }}</p>
      </div>
      <div class="gauge" aria-hidden="true">
        <svg viewBox="0 0 84 84">
          <circle cx="42" cy="42" r="37" stroke="currentColor" stroke-opacity=".12"/>
          <circle v-if="card.value" cx="42" cy="42" r="37" pathLength="100" transform="rotate(-90 42 42)" stroke="currentColor" stroke-linecap="round" :stroke-dasharray="card.value + ' 100'"/>
        </svg>
        <AppIcon :name="card.icon"/>
      </div>
    </section>
  </div>
</template>

<style scoped>
.metrics { display: grid; grid-template-columns: repeat(3, minmax(0,1fr)); gap: var(--gap); }
.metric { display: flex; align-items: center; justify-content: space-between; padding: 21px var(--pad); gap: 8px; }
h2 { font-size: 14px; font-weight: 500; color: var(--text); }
strong { display: block; font: 600 34px/1.3 var(--font); letter-spacing: -1px; margin: 6px 0; }
small { font-size: .6em; margin-left: 3px; }
.unknown { font-size: 21px; line-height: 44px; }
p { font-size: 13px; color: var(--muted); }
.gauge { position: relative; flex: none; width: clamp(56px,6vw,94px); color: var(--meter); display: grid; place-items: center; }
.gauge > svg:first-child { width: 100%; fill: none; stroke-width: 7; }
.gauge .icon { position: absolute; width: 34%; height: 34%; }
@media (min-width:701px) and (max-width:1140px) {
  .metric { position: relative; padding: 16px; }
  .gauge { position: absolute; right: 14px; top: 14px; width: 38px; }
  .gauge .icon { width: 44%; height: 44%; }
  strong { font-size: 29px; margin-top: 12px; }
}
@media (max-width:700px) {
  .metrics { grid-template-columns: 1fr; gap: 0; border: 1px solid var(--line); background: var(--surface); border-radius: var(--radius); padding: 0 var(--pad); }
  .metric { flex-direction: row-reverse; border: none; border-radius: 0; padding: 14px 0; gap: 14px; box-shadow: none; }
  .metric + .metric { border-top: 1px solid var(--line); }
  .metric > div:first-child { display: grid; flex: 1; grid-template-columns: 1fr auto; align-items: center; gap: 1px 8px; }
  strong, .unknown { grid-area: 1 / 2 / 3; font-size: 23px; line-height: 1.4; margin: 0; }
  .unknown { font-size: 15px; }
  p { font-size: 12px; }
  .gauge { width: 42px; }
  .gauge .icon { width: 46%; height: 46%; }
}
</style>
