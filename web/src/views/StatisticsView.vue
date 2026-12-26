<script setup lang="ts">
import { computed, ref } from 'vue'
import { ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElOption, ElSelect } from 'element-plus'
import { useRoute } from 'vue-router'
import { readOnly, request } from '../api'
import { formatBytes } from '../format'
import { useResource } from '../useResource'
import AppIcon from '../components/AppIcon.vue'
import MetricStrip from '../components/MetricStrip.vue'
import PageHeader from '../components/PageHeader.vue'
import ListState from '../components/ListState.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'

interface Row { name: string; hits: number; bytes: number }
interface Report {
  hits: number; visitors: number; errors: number; bytes: number; from: string; to: string
  hosts: Row[]; path: Row[]; ip?: Row[]; status: Row[]
  retention_days?: number; managed?: boolean
}
const host = ref(String(useRoute().query.host || ''))
const days = ref(7)
const { data, loading, error, reload, saving, run } = useResource(() => request<Report>(`/server/statistics?host=${encodeURIComponent(host.value)}&days=${days.value}`))
const editing = ref(false)
const retention = ref(7)
async function saveRetention() {
  if (await run(() => request('/server/statistics/retention', {
    method: 'PUT', body: JSON.stringify({ days: retention.value }),
  }), '已保存访问日志保留天数')) editing.value = false
}
const groups = computed(() => {
  const d = data.value
  if (!d) return []
  const items = [
    { title: '热门路径', rows: d.path },
    { title: '响应状态码', rows: d.status },
  ]
  if (d.ip) items.push({ title: '访客 IP', rows: d.ip })
  if (!host.value) items.unshift({ title: '访问域名', rows: d.hosts })
  return items
})
const metrics = computed(() => {
  const d = data.value
  return !d ? [] : [
    { label: '请求量', value: d.hits.toLocaleString() }, { label: '发送流量', value: formatBytes(d.bytes) },
    { label: '独立访客 IP', value: d.visitors.toLocaleString() }, { label: '错误请求', value: d.errors.toLocaleString(), danger: !!d.errors, detail: d.hits ? '占比 ' + (d.errors / d.hits * 100).toFixed(1) + '%' : '' },
  ]
})
</script>

<template>
  <div class="page">
    <PageHeader title="网站统计" :description="data ? data.from + ' 至 ' + data.to + ' · 服务器本地时间' : undefined">
      <el-select v-model="host" filterable clearable placeholder="全部域名" aria-label="选择域名" style="width: 205px" @change="reload">
        <el-option v-for="row in data?.hosts" :key="row.name" :label="row.name" :value="row.name"/>
      </el-select>
      <div class="segments"><button v-for="n in [1,7,30]" :key="n" :aria-pressed="days === n" @click="days = n; reload()">{{ n === 1 ? '今天' : '近 ' + n + ' 天' }}</button></div>
      <el-button v-if="!readOnly && data?.retention_days != null" @click="retention = data.retention_days; editing = true">访问日志设置</el-button>
      <el-button :loading="loading" aria-label="刷新" @click="reload"><AppIcon v-if="!loading" name="refresh"/></el-button>
    </PageHeader>
    <ListState :loading="loading && !data" :error="error" @retry="reload">
      <ToolInstallNotice v-if="!readOnly && data?.managed" feature="statistics" @installed="reload"/>
      <MetricStrip :items="metrics"/>
      <section v-if="!data?.hits" class="panel state"><AppIcon name="sites"/><h3>暂无访问记录</h3><p>面板托管的网站和反向代理收到访问请求后，会自动汇总到这里。</p></section>
      <div v-else class="groups">
        <section v-for="g in groups" :key="g.title" class="panel">
          <div class="panel-h"><h2>{{ g.title }}</h2><span class="muted">请求量 · 流量</span></div>
          <div class="ranks">
            <div v-for="r in g.rows" :key="r.name" class="rank">
              <span :class="{ danger: g.title === '响应状态码' && Number(r.name) >= 400 }">{{ r.name }}</span>
              <strong>{{ r.hits.toLocaleString() }}</strong><span class="muted">{{ formatBytes(r.bytes) }}</span>
              <i :style="{width: (100*r.hits/g.rows[0].hits) + '%'}"/>
            </div>
          </div>
        </section>
      </div>
    </ListState>
    <el-dialog v-model="editing" width="440px" title="访问日志设置" :close-on-click-modal="false">
      <el-form label-position="top" @submit.prevent="saveRetention">
        <el-form-item label="原始日志保留天数">
          <el-input v-model.number="retention" type="number" min="1" step="1" required><template #append>天</template></el-input>
        </el-form-item>
        <p class="hint">这台服务器上的所有托管网站共用此设置。访问日志每天轮换，上一份归档会在下次轮换时压缩。调整后从下一次轮换生效，历史统计保留。</p>
        <p v-if="!data?.managed" class="hint">当前服务器尚未由面板管理 Nginx，接管后会自动启用日志轮换。</p>
      </el-form>
      <template #footer>
        <el-button @click="editing = false">取消</el-button>
        <el-button type="primary" :loading="saving" :disabled="!Number.isInteger(retention) || retention < 1" @click="saveRetention">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.groups { display: grid; gap: var(--gap); grid-template-columns: repeat(auto-fit,minmax(min(400px,100%),1fr)); align-items: start; }
.ranks { overflow-y: auto; max-height: 440px; padding: 6px var(--pad) 12px; }
.rank { display: grid; grid-template-columns: minmax(0,1fr) auto 94px; align-items: center; gap: 10px; padding: 12px 0; position: relative; overflow-wrap: anywhere; font-variant-numeric: tabular-nums; border-bottom: 1px solid var(--line); }
.rank i { position: absolute; bottom: -1px; height: 2px; background: var(--accent); }
.muted { text-align: right; font-size: 13px; }
</style>
