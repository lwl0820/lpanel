<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { formatBytes, formatPercent, usagePercent } from '../format'
import type { MonitorSummary } from '../server-monitor-api'
import AppIcon from './AppIcon.vue'

const props = defineProps<{ data?: MonitorSummary; error: string }>()
const cards = computed(() => {
  const d = props.data
  if (!d) return []
  const capacity = (used: number, total: number) => `${formatBytes(used)} / ${formatBytes(total)}`
  const load = d.load_average?.[0] ?? null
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
    { icon: 'monitor', label: '平均负载', color: 'var(--violet)', value: load, detail: '近 1 分钟' },
  ] as const
})
// 负载按逻辑处理器数量显示刻度，数值保留原始负载。
const levels = computed(() => cards.value.map(c => c.icon === 'monitor'
  ? Math.min(100, (c.value ?? 0) * 100 / (props.data?.cpu_logical_count || 1)) : c.value ?? 0))
const recent = ref<number[][]>([])
watch(levels, values => {
  if (values.length) recent.value = [...recent.value.slice(-29), values]
}, { immediate: true })
</script>

<template>
  <div v-if="error" class="banner bad" role="status"><AppIcon name="alert"/>{{ error }}</div>
  <div v-else-if="!data" class="panel panel-b muted" role="status">正在读取服务器用量…</div>
  <div v-else class="metrics">
    <section v-for="(card,i) in cards" :key="card.icon" class="panel metric" :style="{ '--meter': card.color }">
      <div class="reading">
        <h2><AppIcon :name="card.icon"/>{{ card.label }}</h2>
        <strong v-if="card.value === null" class="unknown">{{ card.icon === 'cpu' ? '采样中' : '暂不可用' }}</strong>
        <strong v-else-if="card.icon === 'monitor'">{{ card.value.toFixed(2) }}</strong>
        <strong v-else>{{ formatPercent(card.value).slice(0,-1) }}<small>%</small></strong>
        <p>{{ card.detail }}</p>
      </div>
      <div v-if="card.value !== null" class="gauge" aria-hidden="true">
        <svg viewBox="0 0 84 84">
          <circle cx="42" cy="42" r="37" stroke="currentColor" stroke-opacity=".12"/>
          <circle v-if="levels[i]" cx="42" cy="42" r="37" pathLength="100" transform="rotate(-90 42 42)" stroke="currentColor" stroke-linecap="round" :stroke-dasharray="levels[i] + ' 100'"/>
        </svg>
        <AppIcon :name="card.icon"/>
      </div>
      <svg v-if="card.value !== null && recent.length > 1" class="spark" viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
        <polyline :points="recent.map((sample,k) => k * 100 / (recent.length-1) + ',' + (100-sample[i])).join(' ')" vector-effect="non-scaling-stroke"/>
      </svg>
      <div v-if="card.value !== null" class="track" aria-hidden="true"><div :style="{ width: levels[i] + '%' }"/></div>
    </section>
  </div>
</template>

<style scoped>
.metrics { display: grid; grid-template-columns: repeat(4,minmax(0,1fr)); gap: var(--gap); }
.metric { position: relative; display: flex; align-items: center; padding: clamp(10px,1.65vh,18px) var(--pad); gap: 14px; }
.metric h2 { white-space: nowrap; display: flex; align-items: center; gap: 7px; font-size: 13px; font-weight: 500; color: var(--secondary); }
h2 .icon { color: var(--meter); }
strong { display: block; font: 600 clamp(23px,2vw,32px)/1.2 var(--font); letter-spacing: -.8px; margin: 5px 0; }
small { font-size: .62em; margin-left: 3px; }
.unknown { font-size: 17px; }
p { font-size: 12px; color: var(--muted); }
.spark { width: 35%; height: 39%; position: absolute; right: 7%; top: 29%; fill: none; stroke: var(--meter); stroke-width: 1.8; overflow: visible; }
.track { position: absolute; right: 7%; top: 49%; width: 30%; height: 5px; border-radius: 5px; background: var(--soft); overflow: hidden; margin-left: auto; }
.track div { background: var(--meter); height: 100%; border-radius: inherit; }
.spark + .track { display: none; }
.gauge { position: relative; flex: none; width: clamp(48px,5vw,81px); color: var(--meter); display: none; place-items: center; }
.gauge > svg:first-child { width: 100%; fill: none; stroke-width: 7; }
.gauge .icon { position: absolute; width: 34%; height: 34%; }
[data-layout=top] .gauge { display: grid; order: -1; }
[data-layout=top] .spark,[data-layout=top] .track,[data-layout=top] h2 .icon, [data-layout=tasks] .spark { display: none; }
[data-layout=tasks] .track { position: static; display: block; width: 100%; margin-top: 6px; }
[data-layout=tasks] .metric { display: flex; flex-direction: column; align-items: stretch; gap: 4px; justify-content: center; }
[data-layout=tasks] strong { font-family: Georgia,serif; font-weight: 500; }
:is([data-layout=top],[data-layout=tasks],[data-layout=workbench]) .metrics { background: var(--surface); gap: 0; border: 1px solid var(--line); border-radius: var(--radius); }
:is([data-layout=top],[data-layout=tasks],[data-layout=workbench]) .metric { border: 0; border-radius: inherit; box-shadow: none; }
:is([data-layout=top],[data-layout=tasks],[data-layout=workbench]) .metric + .metric { border-radius: 0; border-left: 1px solid var(--line); }
[data-layout=workbench] strong { font-family: var(--mono); }
@media(max-height:800px) and (min-width:701px) {
  .metric { padding-block: 8px; }
  strong { font-size: 24px; margin-block: 2px; }
}
@media(max-width:1200px) {
  .metric { gap: 7px; padding: 10px 12px; }
  .spark,.track { width: 26%; }
  .gauge { width: 44px; }
}
@media(max-width:960px) {
  [data-layout=top] .gauge,.spark,.track { display: none; }
  .metric h2 { font-size: 12px; }
}
@media(max-width:700px) {
  .metrics { grid-template-columns: 1fr 1fr; gap: 6px; }
  .metric { padding: 6px 10px; }
  .reading { width: 100%; }
  strong { margin: 3px 0 0; font-size: 20px; }
  p { font-size: 11px; }
  :is([data-layout=top],[data-layout=tasks],[data-layout=workbench]) .metric:nth-child(3) { border-left: none; }
}
</style>
