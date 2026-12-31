<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import { formatPercent, formatTime } from '../format'
import { darkMode, layout } from '../theme'
import type { MonitorRange } from '../server-monitor-api'

const props = defineProps<{
  range: MonitorRange
  times: number[]
  series: { label: string; color: string; values: (number | null)[] }[]
  raw?: boolean
}>()
const canvas = useTemplateRef('canvas')
const width = ref(0)
const chartHeight = ref(158)
const cursor = ref<number>()
const stamp = (at: number) => formatTime(new Date(at * 1000).toISOString())
const valueText = (n: number | null) => n === null ? '暂无数据' : props.raw ? n.toFixed(2) : formatPercent(n)
const scale = computed(() => {
  if (!props.raw) return 100
  const peak = props.series[0].values.reduce<number>((max, n) => Math.max(max, n ?? 0), 0)
  return Math.ceil(peak || 1)
})
const ticks = computed(() => {
  const { from, to } = props.range
  const count = width.value < 370 ? 2 : 4
  return Array.from({ length: count + 1 }, (_, i) => {
    const time = stamp(from + (to - from) * i / count)
    return to - from > 86400 ? time.slice(5,10) : time.slice(11)
  })
})
const latest = computed(() => props.series.map(({ values }) => {
  for (let i = values.length - 1; i >= 0; i--) {
    if (values[i] !== null) return values[i]
  }
  return null
}))
const fraction = (at: number) => (at - props.range.from) / (props.range.to - props.range.from)
const position = computed(() => cursor.value === undefined ? 0 : fraction(props.times[cursor.value]) * 100)
watch(() => props.times, () => { cursor.value = undefined })
function inspect(event: globalThis.PointerEvent) {
  const { left, width } = canvas.value!.getBoundingClientRect()
  const at = props.range.from + (event.clientX - left) / width * (props.range.to - props.range.from)
  let lo = 0
  let hi = props.times.length - 1
  while (lo < hi) {
    const mid = Math.floor((lo + hi) / 2)
    if (props.times[mid] < at) lo = mid + 1
    else hi = mid
  }
  cursor.value = lo && at - props.times[lo-1] < props.times[lo] - at ? lo-1 : lo
}
function move(step: number) {
  const end = props.times.length - 1
  cursor.value = Math.max(0, Math.min(end, (cursor.value ?? end) + step))
}
watch(canvas, (element, _, onCleanup) => {
  if (!element) return
  const observer = new window.ResizeObserver(([entry]) => {
    width.value = entry.contentRect.width
    chartHeight.value = entry.contentRect.height
  })
  observer.observe(element)
  onCleanup(() => observer.disconnect())
})
watch([canvas, width, () => props.range, () => props.series, darkMode, layout, chartHeight], ([element, w]) => {
  const height = chartHeight.value
  if (!element || !w || !height) return
  const ctx = element.getContext('2d')
  if (!ctx) return
  const ratio = window.devicePixelRatio
  element.width = Math.ceil(w * ratio)
  element.height = height * ratio
  ctx.scale(ratio, ratio)
  ctx.lineWidth = 2
  ctx.lineJoin = 'round'
  const style = window.getComputedStyle(element)
  for (const line of props.series) {
    const color = style.getPropertyValue(line.color).trim()
    const gradient = ctx.createLinearGradient(0,0,0,height)
    gradient.addColorStop(0, color + '46')
    gradient.addColorStop(1, color + '06')
    ctx.strokeStyle = color
    let start = 0
    // 采样间隔超过 90 秒时分段填色，避免在数据断档处连线。
    for (let i = 0; i < props.times.length; i++) {
      const value = line.values[i]
      if (value === null) continue
      const x = fraction(props.times[i]) * w
      const y = height - 2 - value / scale.value * (height - 4)
      if (i === 0 || line.values[i-1] === null || props.times[i] - props.times[i-1] > 90) {
        start = i
        ctx.beginPath()
        ctx.moveTo(x,y)
      } else ctx.lineTo(x,y)
      if (i === props.times.length - 1 || line.values[i+1] === null || props.times[i+1] - props.times[i] > 90) {
        if (start === i) {
          ctx.fillStyle = color
          ctx.arc(x,y,2,0,Math.PI * 2)
        } else {
          ctx.stroke()
          ctx.lineTo(x,height)
          ctx.lineTo(fraction(props.times[start]) * w,height)
          ctx.fillStyle = gradient
        }
        ctx.fill()
      }
    }
  }
}, { flush: 'post' })
</script>

<template>
  <figure class="trend">
    <figcaption>
      <span v-for="(line,i) in series" :key="line.label" :style="{ '--series': 'var(' + line.color + ')' }">
        {{ line.label }}<b>{{ valueText(latest[i]) }}</b>
      </span>
      <slot/>
    </figcaption>
    <div class="plot">
      <div v-for="i in [0,1,2,3,4]" :key="i" class="tick" :style="{top: i * 25 + '%'}">
        <span>{{ raw ? +(scale * (4-i) / 4).toFixed(2) : (4-i)*25 + '%' }}</span>
      </div>
      <canvas ref="canvas" tabindex="0" role="slider" :aria-label="series.map(line => line.label).join('、') + '历史采样'"
        :aria-valuemin="0" :aria-valuemax="times.length - 1" :aria-valuenow="cursor ?? times.length - 1"
        :aria-valuetext="stamp(times[cursor ?? times.length - 1]) + ' ' + series.map(line => line.label + valueText(line.values[cursor ?? times.length - 1])).join('，')"
        @pointerdown="inspect" @pointermove="inspect" @pointerleave="$event.pointerType === 'mouse' && (cursor = undefined)"
        @keydown.left.prevent="move(-1)" @keydown.right.prevent="move(1)" @keydown.home.prevent="cursor = 0" @keydown.end.prevent="cursor = times.length - 1"
        @focus="cursor ??= times.length - 1" @blur="cursor = undefined" @keydown.esc="cursor = undefined"/>
      <div v-if="cursor !== undefined" class="probe" :style="{ left: position + '%' }">
        <div class="reading" :class="{ flip: position > 50 }">
          {{ stamp(times[cursor]) }}
          <div v-for="line in series" :key="line.label">{{ line.label }} {{ valueText(line.values[cursor]) }}</div>
        </div>
      </div>
      <div class="axis"><span v-for="(tick,i) in ticks" :key="i">{{ tick }}</span></div>
    </div>
  </figure>
</template>

<style scoped>
.trend { min-width: 0; display: flex; flex-direction: column; }
figcaption, figcaption span, .axis { display: flex; align-items: center; }
figcaption { flex-wrap: wrap; gap: 6px 18px; min-height: 30px; margin-bottom: 13px; font-size: 13px; }
figcaption span { gap: 6px; }
figcaption span::before { content: ''; width: 9px; height: 9px; border-radius: 3px; background: var(--series); }
figcaption :deep(.el-select) { margin-left: auto; width: 116px; }
.plot { flex: 1; min-height: 115px; position: relative; margin: 0 2px 32px 40px; }
canvas { display: block; width: 100%; height: 100%; position: absolute; inset: 0; cursor: crosshair; touch-action: pan-y; }
.tick { position: absolute; width: 100%; border-top: 1px dashed var(--line); }
.tick span { position: absolute; right: calc(100% + 8px); transform: translateY(-54%); }
.tick span, .axis { color: var(--muted); font-size: 12px; }
.axis { position: absolute; width: 100%; top: calc(100% + 10px); justify-content: space-between; }
.probe { position: absolute; inset-block: 0; border-left: 1px dashed var(--muted); pointer-events: none; }
.reading { position: absolute; top: 12%; left: 6px; padding: 10px 12px; background: #122d31f5; color: white; border-radius: 10px; white-space: nowrap; font-size: 12px; }
.flip { right: 6px; left: auto; }
</style>
