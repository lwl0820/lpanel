<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { ElAlert, ElButton, ElForm, ElFormItem, ElOption, ElSelect, ElSwitch } from 'element-plus'
import type { Operation } from '../api'
import { serverTime as timeAPI, type ServerTimeStatus } from '../server-time-api'
import { errorText } from '../format'
import { waitOperation } from '../operation'
import ListState from '../components/ListState.vue'
import AppIcon from '../components/AppIcon.vue'
import OperationBanner from '../components/OperationBanner.vue'
import PageHeader from '../components/PageHeader.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'

const status = shallowRef<ServerTimeStatus>()
const zones = shallowRef<string[]>()
const timezone = ref('')
const loading = ref(true)
const installing = ref(false)
const submitting = ref(false)
const loadError = ref('')
const zonesError = ref('')
const actionError = ref('')
const result = ref('')
const operation = shallowRef<Operation | null>(null)
const lifetime = new AbortController()
const { signal } = lifetime
let statusRequest: AbortController | undefined
let timer: number

async function loadStatus() {
  const request = new AbortController()
  statusRequest = request
  try {
    const current = await timeAPI.status(request.signal)
    if (request.signal.aborted) return
    status.value = current
    loadError.value = ''
  } catch (e) {
    if (!request.signal.aborted) loadError.value = errorText(e, '无法读取服务器时间')
  } finally {
    if (statusRequest === request) {
      loading.value = false
      statusRequest = undefined
    }
  }
}

async function loadZones() {
  zonesError.value = ''
  try {
    const response = await timeAPI.zones(signal)
    if (!signal.aborted) zones.value = response.zones
  } catch (e) {
    if (!signal.aborted) zonesError.value = errorText(e, '无法读取时区列表')
  }
}

async function change(run: () => Promise<ServerTimeStatus | Operation>, success: string) {
  if (submitting.value || loadError.value) return
  statusRequest?.abort()
  submitting.value = true
  actionError.value = ''
  result.value = ''
  operation.value = null
  try {
    const response = await run()
    if (signal.aborted) return
    if ('id' in response) {
      const completed = await waitOperation(id => timeAPI.operation(id, signal), response, {
        signal,
        onUpdate: value => { operation.value = value },
      })
      if (completed.status === 'success') result.value = success
    } else {
      status.value = response
      result.value = success
    }
  } catch (e) {
    if (signal.aborted) return
    actionError.value = errorText(e, operation.value ? '无法确认同步结果' : '操作失败，请重试')
    operation.value = null
  } finally {
    if (!signal.aborted) {
      await loadStatus()
      submitting.value = false
    }
  }
}

async function saveTimezone() {
  if (!timezone.value || timezone.value === status.value?.timezone) return
  const selection = timezone.value
  await change(async () => {
    const updated = await timeAPI.setTimezone(selection, signal)
    timezone.value = ''
    return updated
  }, '时区已更新')
}

function setAuto(value: string | number | boolean) {
  return change(() => timeAPI.setAuto(value === true, signal), '自动校时设置已更新')
}

function syncNow() {
  return change(() => timeAPI.sync(signal), '本次时间同步成功')
}

onMounted(() => {
  void loadStatus()
  void loadZones()
  timer = window.setInterval(() => {
    if (!statusRequest && !submitting.value && !installing.value) void loadStatus()
  }, 5000)
})
onBeforeUnmount(() => {
  window.clearInterval(timer)
  statusRequest?.abort()
  lifetime.abort()
})
</script>

<template>
  <div class="page">
    <PageHeader title="时区与时间同步"/>
    <ListState :loading="loading" :error="status ? '' : loadError" @retry="loadStatus">
      <template v-if="status">
        <el-alert v-if="loadError" :title="loadError" role="alert" type="error" :closable="false" show-icon/>
        <OperationBanner :operation="operation" label="同步时间" @close="operation = null"/>
        <el-alert v-if="actionError" :title="actionError" role="alert" type="error" :closable="false" show-icon/>
        <p v-if="result" class="banner ok" role="status"><AppIcon name="check"/>{{ result }}</p>
        <ToolInstallNotice v-model:installing="installing" feature="time" :missing="status.missing_tools ?? []" :disabled="submitting || !!loadError" @installed="loadStatus"/>
        <div class="settings-grid">
          <section class="summary-box">
            <h2><AppIcon name="clock"/>服务器当地时间</h2>
            <time :datetime="status.server_time">
              <strong>{{ status.server_time.slice(11,19) }}</strong>
              {{ status.server_time.slice(0,10) }} · {{ status.timezone || '时区未知' }}
            </time>
            <span class="sync-state">
              <AppIcon :name="status.synchronized ? 'check' : 'info'"/>
              {{ status.synchronized === null ? '同步状态未知' : status.synchronized ? '已同步' : '未同步' }}
            </span>
          </section>
          <div class="page">
            <section class="panel">
              <div class="panel-h"><h2>服务器时区</h2></div>
              <el-form label-position="top" class="panel-b" @submit.prevent="saveTimezone">
                <el-form-item label="更换时区" for="server-time-zone">
                  <el-select id="server-time-zone" v-model="timezone" name="timezone" filterable placeholder="选择或搜索时区"
                    :disabled="submitting || !!loadError || !zones?.length" :loading="!zones && !zonesError">
                    <el-option v-for="zone in zones" :key="zone" :label="zone" :value="zone"/>
                  </el-select>
                </el-form-item>
                <div v-if="zonesError" class="banner bad">
                  <p class="txt" role="alert">{{ zonesError }}</p><button type="button" class="link" @click="loadZones">重新加载时区</button>
                </div>
                <el-button v-else native-type="submit" type="primary" :disabled="submitting || !!loadError || !zones?.length || !timezone || timezone === status.timezone">保存时区</el-button>
              </el-form>
            </section>
            <section class="panel">
              <div class="panel-h"><h2>时间同步</h2></div>
              <div class="panel-b">
                <div class="setting-line">
                  <div>
                    <b>自动校时</b>
                    <span class="sub">{{ status.auto_sync === null ? (status.can_set_auto ? '状态未知' : '不可用') : status.auto_sync ? '已开启' : '已关闭' }}</span>
                  </div>
                  <el-switch v-if="status.auto_sync !== null || status.can_set_auto" :model-value="status.auto_sync === true" aria-label="自动校时"
                    :disabled="submitting || !!loadError || installing || !status.can_set_auto || status.auto_sync === null" @change="setAuto"/>
                </div>
                <div class="setting-line">
                  <div>
                    <b>手动校时</b>
                    <p v-if="status.message && !status.missing_tools?.length" class="sub">{{ status.message }}</p>
                    <p v-else-if="!status.can_sync_now && !status.missing_tools?.length" class="sub">当前无法立即同步。</p>
                  </div>
                  <el-button :disabled="submitting || !!loadError || installing || !status.can_sync_now" @click="syncNow"><AppIcon name="refresh"/>立即同步</el-button>
                </div>
              </div>
            </section>
          </div>
        </div>
      </template>
    </ListState>
  </div>
</template>

<style scoped>
time { display: block; margin: 24px 0; overflow-wrap: anywhere; }
time strong { display: block; font-size: clamp(32px,3.6vw,50px); letter-spacing: -1.5px; line-height: 1.3; margin-bottom: 6px; }
.sync-state { display: flex; align-items: center; gap: 7px; color: var(--summary-text); font-size: 13px; }
</style>
