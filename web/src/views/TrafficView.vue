<script setup lang="ts">
import { computed, ref } from 'vue'
import { ElOption, ElSelect } from 'element-plus'
import { request, readOnly } from '../api'
import { useMonitorPoll } from '../useMonitorPoll'
import { formatBytes } from '../format'
import AppIcon from '../components/AppIcon.vue'
import MetricStrip from '../components/MetricStrip.vue'
import PageHeader from '../components/PageHeader.vue'

interface Counter { rx: number; tx: number }
interface Traffic {
  totals: Counter & { down: number; up: number; today: number; month: number }
  devices: { device: string }[]
  months: (Counter & { month: string })[]
  days: (Counter & { day: string })[]
}
const device = ref('')
const { data, error, refresh } = useMonitorPoll(signal => request<Traffic>('/server/traffic?device=' + encodeURIComponent(device.value), { signal }), '读取流量失败')
const max = computed(() => Math.max(1, ...(data.value?.days.map(d => d.rx + d.tx) ?? [])))
const counters = computed(() => {
  const t = data.value?.totals
  return !t ? [] : [
    { label: '实时下载', value: formatBytes(t.down) + '/s', detail: '已接收 ' + formatBytes(t.rx) },
    { label: '实时上传', value: formatBytes(t.up) + '/s', detail: '已发送 ' + formatBytes(t.tx) },
    { label: '今日流量', value: formatBytes(t.today), detail: '本月 ' + formatBytes(t.month) },
    { label: '累计流量', value: formatBytes(t.rx + t.tx), detail: '从启用监控开始' },
  ]
})
</script>

<template>
  <div class="page">
    <PageHeader title="网络流量">
      <router-link v-if="!readOnly" class="link" to="/alerts">流量告警<AppIcon name="arrow"/></router-link>
      <el-select v-model="device" aria-label="网卡" style="width: 160px" @change="refresh">
        <el-option label="全部网卡" value=""/><el-option v-for="item in data?.devices" :key="item.device" :value="item.device" :label="item.device"/>
      </el-select>
    </PageHeader>
    <div v-if="error" class="banner bad">{{ error }} <button class="link" @click="refresh">重新读取</button></div>
    <template v-if="data">
      <MetricStrip :items="counters"/>
      <div class="breakdown">
        <section class="panel daily">
          <div class="panel-h"><h2>近 30 天流量</h2><div class="inline legend"><span>下载</span><span>上传</span></div></div>
          <div v-if="data.days.length" class="chart">
            <div class="scale"><span>{{ formatBytes(max) }}</span><span>{{ formatBytes(max/2) }}</span><span>0</span></div>
            <div class="bars">
              <div v-for="d in data.days" :key="d.day" class="bar" tabindex="0">
                <div class="tip">{{ d.day }}<br>下载 {{ formatBytes(d.rx) }}<br>上传 {{ formatBytes(d.tx) }}</div>
                <i class="tx" :style="{ height: (d.tx / max * 100) + '%' }"/>
                <i class="rx" :style="{ height: (d.rx / max * 100) + '%' }"/>
                <span>{{ d.day.slice(5) }}</span>
              </div>
            </div>
          </div>
          <div v-else class="panel-b muted">等待网卡采样</div>
          <div class="panel-f hint">流量按服务器本地时间统计，合计下载与上传。已排除回环、Docker 网桥和 veth 接口。</div>
        </section>
        <section class="panel list-panel">
          <div class="panel-h"><h2>月度流量</h2></div>
          <div class="tbl-wrap"><table class="rtable">
            <thead><tr><th>月份</th><th>下载</th><th>上传</th><th>合计</th></tr></thead>
            <tbody><tr v-for="m in data.months" :key="m.month"><td><strong>{{ m.month }}</strong></td><td data-label="下载">{{ formatBytes(m.rx) }}</td><td data-label="上传">{{ formatBytes(m.tx) }}</td><td data-label="合计" class="sum">{{ formatBytes(m.rx+m.tx) }}</td></tr></tbody>
          </table></div>
        </section>
      </div>
    </template>
  </div>
</template>

<style scoped>
.breakdown { display: flex; flex-direction: column; gap: var(--gap); flex: 1; min-height: 0; }
.breakdown > .panel { flex: 1; min-height: 0; overflow: auto; }
.breakdown .daily { flex: 1.2; }
@media(min-width:600px) and (max-height:540px) {
  .breakdown { flex-direction: row; }
}
.stage:has(.dock.open) .breakdown { flex-direction: row; }
.chart { display: flex; gap: 12px; margin: 28px var(--pad) 48px; height: clamp(120px,19vh,205px); font-size: 12px; color: var(--muted); }
.scale { display: flex; flex-direction: column; justify-content: space-between; align-items: end; margin-block: -9px; }
.bars { flex: 1; display: flex; border-block: 1px solid var(--line); background: linear-gradient(to bottom,transparent calc(50% - .5px),var(--line) 50%,transparent calc(50% + .5px)); }
.bar { position: relative; flex: 1; display: flex; flex-direction: column; justify-content: flex-end; align-items: center; }
.bar:hover, .bar:focus { background: var(--tint); }
.bar span { position: absolute; top: calc(100% + 7px); white-space: nowrap; }
.bar:not(:nth-child(5n+1)):not(:last-child) span { display: none; }
.bar:nth-last-child(-n+3):not(:last-child) span { display: none; }
.bar i { width: min(66%,38px); display: block; }
.bar .rx, .legend span:first-child::before { background: var(--accent); }
.bar .tx, .legend span:last-child::before { background: #77a7ef; }
.legend { font-size: 13px; }
.legend span::before { content: ''; display: inline-block; width: 10px; height: 10px; margin-right: 6px; border-radius: 3px; }
.tip { position: absolute; visibility: hidden; top: 0; z-index: 2; white-space: nowrap; background: var(--ink); color: var(--surface); padding: 9px 13px; border-radius: 8px; }
.bar:nth-last-child(-n+5) .tip { right: 0; }
.bar:hover .tip, .bar:focus .tip { visibility: visible; }
@media(min-width:981px) { .sum { text-align: right; } }
@media(max-width:640px) { .bar:not(:first-child):not(:last-child) span { display: none; } }
</style>
