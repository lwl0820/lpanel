<script setup lang="ts">
import type { MonitorSummary } from '../server-monitor-api'
import { activeNode, currentHost } from '../nodes-api'
import ServerStack from './ServerStack.vue'
defineProps<{ data?: MonitorSummary }>()
</script>

<template>
  <section class="panel host-info">
    <div class="host-id">
      <div>
        <p>当前主机</p>
        <h2>{{ activeNode?.hostname || currentHost() || '—' }}</h2>
        <slot/>
      </div>
      <ServerStack class="art"/>
    </div>
    <div class="host-body">
      <div>
        <p>处理器</p>
        <strong>{{ data?.cpu_model || '型号暂不可用' }}</strong>
      </div>
      <div>
        <p>平均负载</p>
        <dl v-if="data?.load_average">
          <div v-for="(minutes,i) in [1,5,15]" :key="minutes">
            <dt>{{ minutes }} 分钟</dt><dd>{{ data.load_average[i].toFixed(2) }}</dd>
          </div>
        </dl>
        <strong v-else>暂不可用</strong>
      </div>
    </div>
  </section>
</template>

<style scoped>
.host-info { overflow: hidden; display: flex; flex-wrap: wrap; }
.host-id { flex: 1 1 260px; position: relative; background: linear-gradient(118deg,var(--summary-start),var(--summary-end)); min-height: 132px; display: flex; align-items: center; padding: 20px var(--pad); }
.host-id > div { width: 64%; z-index: 1; overflow-wrap: anywhere; color: var(--summary-text); }
.host-id h2 { font-size: 21px; letter-spacing: -.35px; margin: 2px 0 5px; }
.art { position: absolute; width: min(50%,220px); right: -4%; top: 50%; transform: translateY(-48%); }
.host-body { display: flex; flex: 1.4 1 300px; min-width: 0; flex-direction: column; gap: 16px; justify-content: space-around; padding: 18px var(--pad); }
p, dt { font-size: 13px; }
.host-body p, dt { color: var(--muted); }
strong { display: block; margin-top: 4px; overflow-wrap: anywhere; }
dl { display: grid; margin-top: 6px; grid-template-columns: repeat(3,1fr); }
dl > div { display: flex; flex-direction: column-reverse; }
dd { color: var(--ink); font-size: 19px; font-weight: 600; }
@media(min-width:821px) {
  .art { display: none; }
  .host-id { background: none; min-height: 0; padding-block: 16px; border-bottom: 1px solid var(--line); }
  .host-id > div { width: 100%; color: var(--muted); }
  .host-id h2 { font-size: 17px; }
}
</style>
