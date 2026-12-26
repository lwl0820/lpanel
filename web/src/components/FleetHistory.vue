<script setup lang="ts">
import { computed } from 'vue'
import { ElButton } from 'element-plus'
import { fleet, type FleetStep } from '../fleet-api'
import { formatUnix } from '../format'
import { useMonitorPoll } from '../useMonitorPoll'
import ListState from './ListState.vue'
import AppIcon from './AppIcon.vue'

const { data, error, loading, refresh } = useMonitorPoll(fleet.jobs, '读取操作记录失败')
const jobs = computed(() => {
  const map = new Map<string, FleetStep[]>()
  for (const item of data.value || []) {
    if (!map.has(item.job)) map.set(item.job, [])
    map.get(item.job)!.push(item)
  }
  return Array.from(map.values(), steps => ({
    ...steps[0], steps,
    done: steps.filter(s => s.status === 'success').length,
    failed: steps.filter(s => s.status === 'failed').length,
    running: steps.some(s => s.status === 'running' || s.status === 'queued'),
  })).reverse()
})
</script>

<template>
  <section class="panel">
    <div class="panel-h"><h2>执行记录</h2><el-button :loading="loading" @click="refresh"><AppIcon v-if="!loading" name="refresh"/>刷新</el-button></div>
    <ListState :loading="loading && !data" :error="error" :empty="!jobs.length" icon="log" title="还没有批量操作记录" @retry="refresh">
      <details v-for="(job, i) in jobs" :key="job.job" :open="i === 0 || job.running">
        <summary>
          <span class="pill" :class="job.running ? '' : job.failed ? 'bad' : 'ok'">{{ job.running ? '执行中' : job.failed ? '有失败' : '已完成' }}</span>
          <strong>{{ job.label }}</strong>
          <span class="counts">共 {{ job.steps.length }} 台 · 完成 {{ job.done }} 台 · 失败 {{ job.failed }} 台</span>
          <time>{{ job.actor }} · {{ formatUnix(job.created) }}</time>
        </summary>
        <div class="tbl-wrap"><table class="rtable">
          <thead><tr><th>服务器</th><th>批次</th><th>进度</th><th>执行结果</th><th>更新时间</th></tr></thead>
          <tbody><tr v-for="s in job.steps" :key="s.node">
            <td><strong>{{ s.name }}</strong></td>
            <td data-label="批次">第 {{ s.batch }} 批</td>
            <td data-label="进度"><div class="progress" :class="s.status"><span>{{ s.message }}</span><progress :value="s.progress" max="100" :aria-label="s.name + '进度'"/></div></td>
            <td data-label="执行结果"><div class="output">
              <p v-if="s.error" class="form-error">{{ s.error }}</p>
              <details v-if="s.log && (s.log.length > 100 || s.log.trim().includes('\n'))"><summary class="link">查看输出</summary><pre>{{ s.log }}</pre></details>
              <span v-else-if="s.log">{{ s.log }}</span><span v-else-if="!s.error">—</span>
            </div></td>
            <td data-label="更新时间"><time>{{ formatUnix(s.updated) }}</time></td>
          </tr></tbody>
        </table></div>
      </details>
    </ListState>
  </section>
</template>

<style scoped>
.panel > details + details { border-top: 1px solid var(--line); }
summary { cursor: pointer; }
.panel > details > summary { padding: 15px var(--pad); line-height: 2.2; }
summary strong, .counts { margin-left: 12px; }
.counts, time { color: var(--muted); font-size: 13px; }
summary time { float: right; }
.progress { display: grid; gap: 6px; font-size: 13px; }
progress { width: 140px; max-width: 100%; height: 6px; accent-color: var(--accent); }
.failed progress { accent-color: var(--red); }
.output { overflow-wrap: anywhere; white-space: pre-wrap; }
@media(min-width:981px) { th:nth-child(4) { width: 36%; } th:last-child { width: 160px; } }
@media(max-width:700px) { summary time, .counts { display: block; float: none; margin: 0; } }
</style>
