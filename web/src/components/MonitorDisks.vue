<script setup lang="ts">
import AppIcon from './AppIcon.vue'
import { readOnly } from '../api'
import { formatBytes, formatPercent, formatSampleTime, usagePercent } from '../format'
import { serverMonitor } from '../server-monitor-api'
import { useMonitorPoll } from '../useMonitorPoll'

const { data: disks, error: diskError } = useMonitorPoll(serverMonitor.disks, '暂时无法读取磁盘容量')
</script>

<template>
  <section class="panel">
    <div class="panel-h">
      <h2>磁盘空间</h2>
      <div class="inline">
        <span v-if="disks && !diskError" class="sample-time">采样于 {{ formatSampleTime(disks.at) }}</span>
        <router-link v-if="!readOnly" class="link" to="/server/disks">磁盘管理<AppIcon name="chevron"/></router-link>
      </div>
    </div>
    <p v-if="diskError" class="panel-b muted" role="status">{{ diskError }}</p>
    <p v-else-if="!disks" class="panel-b muted">正在读取磁盘…</p>
    <p v-else-if="!disks.disks.length" class="panel-b muted">未发现可用磁盘</p>
    <div v-for="disk in diskError ? [] : disks?.disks" :key="disk.mount" class="volume">
      <AppIcon name="disk"/>
      <div>
        <strong>{{ disk.mount }}</strong><span>{{ formatBytes(disk.used_bytes) }} / {{ formatBytes(disk.total_bytes) }}</span>
        <meter v-if="disk.total_bytes" min="0" :max="disk.total_bytes" :value="disk.used_bytes" :aria-label="disk.mount + ' 已用空间'"/>
      </div>
      <b>{{ formatPercent(usagePercent(disk.used_bytes, disk.total_bytes)) }}</b>
    </div>
  </section>
</template>

<style scoped>
.volume { display: flex; align-items: center; gap: 16px; padding: 16px var(--pad); }
.volume + .volume { border-top: 1px solid var(--line); }
.volume .icon { width: 22px; height: 22px; color: var(--muted); }
.volume div { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; justify-content: space-between; align-items: baseline; gap: 4px; overflow-wrap: anywhere; }
.volume span { font-size: 13px; color: var(--muted); }
meter { width: 100%; height: 14px; }
meter::-webkit-meter-bar { background: var(--soft); border: none; }
meter::-webkit-meter-optimum-value { background: var(--disk); border-radius: 8px; }
</style>
