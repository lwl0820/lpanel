<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef } from 'vue'
import { ElAlert, ElButton, ElInput, ElProgress } from 'element-plus'
import type { Operation } from '../api'
import { serverSwap, type SwapEntry, type SwapStatus } from '../server-swap-api'
import { errorText } from '../format'
import { useOperation } from '../useOperation'
import AppIcon from '../components/AppIcon.vue'
import ListState from '../components/ListState.vue'
import OperationBanner from '../components/OperationBanner.vue'
import PageHeader from '../components/PageHeader.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'

type Edit = { action: 'create' } | { action: 'resize' | 'remove'; entry: SwapEntry }

const status = shallowRef<SwapStatus>()
const loading = ref(true)
const loadError = ref('')
const actionError = ref('')
const submitting = ref(false)
const { operation, label, busy, track } = useOperation(serverSwap.operation)
const installing = ref(false)
const locked = computed(() => loading.value || submitting.value || busy.value || installing.value)
const missing = computed(() => status.value?.missing_tools ?? [])
const cannotToggle = computed(() => missing.value.includes('swapon') || missing.value.includes('swapoff'))
const cannotCreate = computed(() => cannotToggle.value || missing.value.includes('dd') || missing.value.includes('mkswap'))
const dialog = useTemplateRef('dialog')
const edit = shallowRef<Edit>({ action: 'create' })
const sizeMiB = ref<number | ''>('')
const maxMiB = 1048576
const bytesPerMiB = 1024 ** 2
const typeLabels = { file: '交换文件', partition: '交换分区', unknown: '未知' }
const actionLabels = { create: '新建交换文件', resize: '调整容量', remove: '删除交换文件' }
const numberFormat = new Intl.NumberFormat('zh-CN', { maximumFractionDigits: 2 })

function formatCapacity(bytes: number | null) {
  if (bytes === null) return '未知'
  if (bytes === 0) return '0 B'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  const unit = Math.min(units.length - 1, Math.floor(Math.log2(bytes) / 10))
  return `${numberFormat.format(bytes / 1024 ** unit)} ${units[unit]}`
}

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    status.value = await serverSwap.status()
  } catch (e) {
    status.value = undefined
    loadError.value = errorText(e, '无法读取交换空间')
  } finally {
    loading.value = false
  }
}
let unmounted = false
onBeforeUnmount(() => { unmounted = true })
onMounted(load)

async function change(text: string, success: string, send: () => Promise<Operation>) {
  if (locked.value) return
  submitting.value = true
  actionError.value = ''
  operation.value = null
  try {
    const started = await send()
    if (unmounted) return
    const result = await track(started, text, success)
    if (result) await load()
  } catch (e) {
    actionError.value = errorText(e, '操作失败，请重试')
  } finally {
    submitting.value = false
  }
}

async function openEditor(selection: Edit) {
  edit.value = selection
  sizeMiB.value = selection.action === 'resize' && selection.entry.size_bytes !== null
    ? Math.max(1, Math.round(selection.entry.size_bytes / bytesPerMiB))
    : ''
  await nextTick()
  dialog.value?.showModal()
}

function submitEditor() {
  const selection = edit.value
  const size = Number(sizeMiB.value)
  dialog.value?.close()
  if (selection.action === 'create') {
    return change(actionLabels.create, '交换文件已创建', () => serverSwap.create(size))
  }
  const path = selection.entry.path
  if (selection.action === 'resize') {
    return change(`调整 ${path} 的容量`, '交换文件容量已调整', () => serverSwap.resize(path, size))
  }
  return change(`删除 ${path}`, '交换文件已删除', () => serverSwap.remove(path))
}

function toggle(entry: SwapEntry) {
  const active = !entry.active
  return change(`${active ? '启用' : '停用'} ${entry.path}`, active ? '交换文件已启用' : '交换文件已停用',
    () => serverSwap.setActive(entry.path, active))
}
</script>

<template>
  <div class="page">
    <PageHeader title="交换空间">
      <el-button title="刷新" aria-label="刷新交换空间" :disabled="locked" @click="load"><AppIcon name="refresh"/></el-button>
      <el-button type="primary" :disabled="locked || !status || cannotCreate" @click="openEditor({ action: 'create' })"><AppIcon name="plus"/>新建交换文件</el-button>
    </PageHeader>
    <ToolInstallNotice v-model:installing="installing" feature="swap" :missing="missing" :disabled="locked" @installed="load"/>
    <OperationBanner :operation="operation" :label="label" @close="operation = null"/>
    <el-alert v-if="actionError" :title="actionError" role="alert" type="error" :closable="false" show-icon/>
    <section v-if="status" class="panel panel-b">
      <div class="resource-heading">
        <span class="tile"><AppIcon name="memory"/></span>
        <div>
          <h2>交换空间用量</h2>
          <p class="sub">已用 {{ formatCapacity(status.used_bytes) }} · 已启用 {{ formatCapacity(status.total_bytes) }}</p>
        </div>
      </div>
      <el-progress v-if="status.total_bytes" :stroke-width="9" :percentage="Number((100 * status.used_bytes / status.total_bytes).toFixed(1))" color="var(--cpu)"/>
    </section>
    <section class="panel list-panel">
      <div class="panel-h"><h2>交换文件与分区</h2></div>
      <ListState :loading="loading && !status" :error="loadError" :empty="!status?.entries.length" icon="memory" title="暂无交换项" @retry="load">
        <div class="tbl-wrap" :aria-busy="loading">
          <table class="rtable">
            <thead>
              <tr><th>路径或设备</th><th>容量</th><th>已用</th><th>状态</th><th>操作</th></tr>
            </thead>
            <tbody>
              <tr v-for="entry in status?.entries" :key="entry.path">
                <td>
                  <b class="mono">{{ entry.path }}</b>
                  <span class="sub">{{ typeLabels[entry.type] }} · {{ entry.managed ? '面板创建' : '面板外创建' }}</span>
                </td>
                <td data-label="容量">{{ formatCapacity(entry.size_bytes) }}</td>
                <td data-label="已用">{{ formatCapacity(entry.used_bytes) }}</td>
                <td data-label="状态"><div><span class="pill" :class="entry.active ? 'ok' : 'idle'">{{ entry.active ? '已启用' : '未启用' }}</span></div></td>
                <td>
                  <div v-if="entry.type === 'file'" class="row-act">
                    <el-button v-if="entry.managed" size="small" :disabled="locked || cannotCreate" :aria-label="`调整容量：${entry.path}`" @click="openEditor({ action: 'resize', entry })">调整容量</el-button>
                    <el-button v-if="entry.managed" size="small" :disabled="locked || cannotToggle" :aria-label="`${entry.active ? '停用' : '启用'}：${entry.path}`" @click="toggle(entry)">{{ entry.active ? '停用' : '启用' }}</el-button>
                    <el-button type="danger" text size="small" :disabled="locked || (entry.active && cannotToggle)" :aria-label="`删除：${entry.path}`" @click="openEditor({ action: 'remove', entry })">删除</el-button>
                  </div>
                  <span v-else class="muted">仅可查看</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </ListState>
    </section>
  </div>

  <dialog ref="dialog" class="panel swap-dialog" aria-labelledby="swap-dialog-heading">
    <form @submit.prevent="submitEditor">
      <div class="panel-h"><h2 id="swap-dialog-heading">{{ actionLabels[edit.action] }}</h2></div>
      <div class="panel-b">
        <p v-if="edit.action !== 'create'" class="swap-path">{{ edit.entry.path }}</p>
        <p v-if="edit.action === 'remove'">删除后将释放此文件占用的磁盘空间。</p>
        <div v-else class="swap-capacity">
          <label for="swap-capacity">容量（MiB）</label>
          <el-input id="swap-capacity" v-model="sizeMiB" type="number" min="1" :max="maxMiB" step="1" required aria-describedby="swap-capacity-hint"/>
          <p id="swap-capacity-hint" class="muted">请输入 1 到 1,048,576 之间的整数。1,024 MiB 等于 1 GiB。</p>
        </div>
      </div>
      <div class="panel-f">
        <el-button autofocus @click="dialog?.close()">取消</el-button>
        <el-button :type="edit.action === 'remove' ? 'danger' : 'primary'" native-type="submit">{{ edit.action === 'remove' ? '删除' : edit.action === 'resize' ? '保存' : '创建' }}</el-button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.el-progress { margin-top: 15px; }
th:first-child { width: 27%; }
th:nth-child(4) { width: 106px; }
th:last-child { width: 228px; }
td:last-child { text-align: right; }
.swap-path { font-family: var(--mono); background: var(--wash); border-radius: 8px; padding: 10px; margin-bottom: 20px; overflow-wrap: anywhere; }
.swap-capacity { display: grid; gap: 10px; }
@media(max-width:980px) { td:last-child { text-align: left; } }
</style>
