<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElButton, ElDialog, ElDrawer, ElForm, ElFormItem, ElInput, ElMessage, ElSwitch } from 'element-plus'
import { taskKinds, tasks, taskStatus, type ScheduledTask } from '../tasks-api'
import { errorText, formatUnix } from '../format'
import { confirmAction, useResource } from '../useResource'
import { useMonitorPoll } from '../useMonitorPoll'
import AppIcon from '../components/AppIcon.vue'
import TaskActionFields from '../components/TaskActionFields.vue'
import PageHeader from '../components/PageHeader.vue'
import ListState from '../components/ListState.vue'

const { data, error, loading, saving, run, reload } = useResource(tasks.list)
const route = useRoute()
const empty = (): ScheduledTask => ({ id: '', name: '', enabled: 1, kind: 'script', target: '', days: 30, schedule: '0 3 * * *', started: 0, next: 0 })
const form = ref(empty())
const editing = ref(false)
const history = ref(false)
const current = ref<ScheduledTask>()
const records = useMonitorPoll(signal => tasks.history(current.value?.id ?? '', signal), '读取任务历史失败')
records.paused.value = true
watch(history, open => {
  records.paused.value = !open
  if (!open) void reload()
})
function showHistory(task?: ScheduledTask) {
  current.value = task
  records.data.value = undefined
  history.value = true
}
function edit(task?: ScheduledTask) {
  form.value = task ? { ...task } : empty()
  editing.value = true
}
onMounted(() => {
  if (route.query.backup) {
    edit()
    Object.assign(form.value, { kind: 'backup', target: String(route.query.backup), name: String(route.query.name || '定时备份') })
  }
})
async function save() {
  if (await run(() => tasks.save(form.value), '计划任务已保存')) editing.value = false
}
function toggle(t: ScheduledTask) {
  return run(() => tasks.save({ ...t, enabled: t.enabled ? 0 : 1 }), '执行规则已更新')
}
async function remove(t: ScheduledTask) {
  if (await confirmAction('删除任务', `确定删除「${t.name}」？已开始的任务将继续执行，历史记录保留。`, '删除')) {
    await run(() => tasks.remove(t.id), '任务已删除')
  }
}
async function execute(t: ScheduledTask) {
  if (!await confirmAction('立即运行', `现在执行「${t.name}」？定时规则保持不变。`, '执行')) return
  try { await tasks.run(t.id); showHistory(t) } catch (e) { ElMessage.error(errorText(e, '启动任务失败')) }
}
</script>

<template>
  <div class="page">
    <PageHeader title="计划任务" :description="data && '服务器时间 ' + data.time + ' ' + data.zone">
      <el-button @click="showHistory()"><AppIcon name="log"/>执行记录</el-button>
      <el-button type="primary" @click="edit()"><AppIcon name="plus"/>新建任务</el-button>
    </PageHeader>
    <section class="panel">
      <ListState :loading="loading && !data" :error="error" :empty="!data?.tasks.length" title="还没有计划任务" icon="clock" description="选择操作和执行时间，服务器将按计划自动运行。" @retry="reload">
        <div class="tbl-wrap"><table class="rtable">
          <thead><tr><th>任务</th><th>执行规则</th><th>上次执行</th><th>启用</th><th>操作</th></tr></thead>
          <tbody><tr v-for="t in data?.tasks" :key="t.id">
            <td><strong>{{ t.name }}</strong><span class="sub">{{ taskKinds[t.kind] }}</span></td>
            <td data-label="执行规则"><div><code>{{ t.schedule }}</code><span class="sub">{{ t.enabled ? '下次 ' + formatUnix(t.next) : '已暂停' }}</span></div></td>
            <td data-label="上次执行"><div v-if="t.status"><span class="pill" :class="t.status === 'failed' ? 'bad' : 'ok'">{{ taskStatus[t.status] }}</span><span class="sub">{{ formatUnix(t.started) }}</span></div><span v-else>—</span></td>
            <td data-label="启用"><el-switch :model-value="!!t.enabled" :aria-label="'启用 ' + t.name" :disabled="saving" @change="toggle(t)"/></td>
            <td><div class="row-act"><button class="link" @click="execute(t)">运行</button><button class="link" @click="showHistory(t)">记录</button>
              <button class="link" @click="edit(t)">编辑</button><button class="link danger" @click="remove(t)">删除</button></div></td>
          </tr></tbody>
        </table></div>
      </ListState>
    </section>
    <el-dialog v-model="editing" :title="form.id ? '编辑计划任务' : '新建计划任务'" width="540px" destroy-on-close :close-on-click-modal="false">
      <el-form label-position="top" @submit.prevent="save">
        <el-form-item label="名称" required><el-input v-model="form.name"/></el-form-item>
        <TaskActionFields v-model="form"/>
        <el-form-item label="执行时间" required>
          <el-input v-model="form.schedule" class="mono-input" placeholder="分 时 日 月 星期"/>
          <p class="hint">使用服务器时区，依次填写分、时、日、月、星期。</p>
          <div class="actions shortcuts">
            <button type="button" class="link" @click="form.schedule = '*/5 * * * *'">每 5 分钟</button>
            <button type="button" class="link" @click="form.schedule = '0 * * * *'">每小时</button>
            <button type="button" class="link" @click="form.schedule = '0 3 * * *'">每天 03:00</button>
            <button type="button" class="link" @click="form.schedule = '0 3 * * 1'">每周一 03:00</button>
          </div>
        </el-form-item>
        <div class="actions">
          <el-switch v-model="form.enabled" :active-value="1" :inactive-value="0" active-text="启用" aria-label="启用"/>
          <el-button type="primary" native-type="submit" :loading="saving">保存计划任务</el-button>
        </div>
      </el-form>
    </el-dialog>
    <el-drawer v-model="history" :title="current ? current.name + ' · 执行记录' : '最近执行记录'" size="min(660px, 100%)">
      <ListState :loading="records.loading.value && !records.data.value" :error="records.error.value" :empty="!records.data.value?.length" title="暂无执行记录" @retry="records.refresh">
        <details v-for="(item,index) in records.data.value" :key="item.id" :open="index === 0">
          <summary>
            <span class="pill" :class="item.status === 'failed' ? 'bad' : 'ok'">{{ taskStatus[item.status] }}</span>
            {{ item.name }} · {{ item.manual ? '手动' : '定时' }} · {{ formatUnix(item.started) }}
          </summary>
          <p v-if="item.finished" class="hint">耗时 {{ item.finished - item.started }} 秒</p>
          <p v-if="item.error" class="form-error">{{ item.error }}</p>
          <pre v-if="item.log">{{ item.log }}</pre>
        </details>
      </ListState>
    </el-drawer>
  </div>
</template>

<style scoped>
.shortcuts { width: 100%; margin-top: 6px; font-size: 13px; }
.el-form > .actions { justify-content: space-between; }
details { padding: 12px 0; border-bottom: 1px solid var(--line); }
summary { cursor: pointer; line-height: 2; }
pre { margin-top: 12px; }
@media(min-width:981px) { th:last-child { width: 212px; } th:nth-last-child(2) { width: 78px; } }
</style>
