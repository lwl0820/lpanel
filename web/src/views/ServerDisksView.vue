<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { ElButton } from 'element-plus'
import { type DiskEdit, type DiskInput, type DiskVolume, type ServerDisk, serverDisks } from '../server-disks-api'
import { diskFilesystems, diskRows, MiB } from '../server-disks'
import { errorText, formatBytes } from '../format'
import { useOperation } from '../useOperation'
import AppIcon from '../components/AppIcon.vue'
import DiskActionDialog from '../components/DiskActionDialog.vue'
import ListState from '../components/ListState.vue'
import OperationBanner from '../components/OperationBanner.vue'
import PageHeader from '../components/PageHeader.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'
import RowMenu, { type MenuItem } from '../components/RowMenu.vue'

const disks = shallowRef<ServerDisk[]>([])
const missing = ref<string[]>([])
const installing = ref(false)
const loading = ref(true)
const loadError = ref('')
const submitting = ref(false)
const submitError = ref('')
const dialogOpen = ref(false)
const edit = shallowRef<DiskEdit>()
const { operation, label, busy, track } = useOperation(serverDisks.operation)
const locked = computed(() => loading.value || submitting.value || busy.value || installing.value)
const collapsed = ref(new Set<string>())
const cards = computed(() => disks.value.map(disk => ({
  disk,
  rows: diskRows(disk).map(row => ({ ...row, menu: row.volume ? moreActions(disk, row.volume) : [] })),
})))
const summary = computed(() => {
  if (!disks.value.length) return
  const total = disks.value.reduce((sum, disk) => sum + disk.size_bytes, 0)
  const free = disks.value.flatMap(disk => disk.free).reduce((sum, area) => sum + area.size_mib, 0)
  return `${disks.value.length} 块磁盘 · 总容量 ${formatBytes(total)}` + (free ? ` · 可分区 ${formatBytes(free * MiB)}` : '')
})

let unmounted = false
onBeforeUnmount(() => { unmounted = true })
onMounted(load)
async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const state = await serverDisks.list()
    disks.value = state.disks
    missing.value = state.missing_tools ?? []
  } catch (e) {
    disks.value = []
    missing.value = []
    loadError.value = errorText(e, '无法读取磁盘列表')
  } finally {
    loading.value = false
  }
}

function open(selection: DiskEdit) {
  edit.value = selection
  submitError.value = ''
  dialogOpen.value = true
}

function moreActions(disk: ServerDisk, volume: DiskVolume) {
  const items: MenuItem[] = []
  if (volume.actions.includes('format') && volume.filesystem) {
    items.push({ label: '格式化', icon: 'disk', danger: true, disabled: !diskFilesystems(volume.size_bytes, missing.value).length, onSelect: () => open({ action: 'format', disk, volume }) })
  }
  if (volume.actions.includes('delete')) {
    items.push({ label: '删除分区', icon: 'trash', danger: true, disabled: missing.value.includes('parted'), onSelect: () => open({ action: 'delete', disk, volume }) })
  }
  if (volume.actions.includes('unmount') && !volume.mounts.length) {
    items.push({ label: '取消自动挂载', icon: 'x', onSelect: () => open({ action: 'unmount', disk, volume }) })
  }
  return items
}

async function submit(input: DiskInput) {
  if (locked.value || !edit.value) return
  const selection = edit.value
  const action = selection.action
  const path = selection.action === 'create' ? selection.disk.path : selection.volume.path
  const messages = {
    create: [`在 ${path} 新建分区`, '分区已创建'],
    format: [`格式化 ${path}`, '格式化完成，可挂载到目录'],
    delete: [`删除分区 ${path}`, '分区已删除'],
    mount: [`挂载 ${path}`, '挂载成功'],
    unmount: [`卸载 ${path}`, '分区已卸载'],
  }
  if (selection.action === 'unmount' && !selection.volume.mounts.length) {
    messages.unmount = [`取消 ${path} 的自动挂载`, '已取消自动挂载']
  }
  submitting.value = true
  submitError.value = ''
  operation.value = null
  try {
    const started = await serverDisks.change(selection.disk, action, input)
    if (unmounted) return
    dialogOpen.value = false
    const [text, success] = messages[action]
    const result = await track(started, text, success, '未能读取操作结果，请核对磁盘状态')
    if (unmounted) return
    if (!result) operation.value = null
    await load()
  } catch (e) {
    submitError.value = errorText(e, '无法提交磁盘操作')
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="page disks">
    <PageHeader title="磁盘管理" :description="summary">
      <el-button :loading="loading" :disabled="locked" title="刷新" aria-label="刷新磁盘" @click="load"><AppIcon v-if="!loading" name="refresh"/><span class="refresh-text">刷新</span></el-button>
    </PageHeader>
    <ToolInstallNotice v-model:installing="installing" feature="disks" :missing="missing" :disabled="locked" @installed="load"/>
    <OperationBanner :operation="operation" :label="label" @close="operation = null"/>
    <div v-if="!disks.length && !missing.includes('lsblk')" class="panel">
      <ListState :loading="loading" :error="loadError" empty icon="disk" title="未发现磁盘" description="连接磁盘后，点击刷新重新读取。" @retry="load"/>
    </div>
    <div v-if="cards.length" class="page scroll-region">
      <section v-for="{ disk, rows } in cards" :key="disk.path" class="panel drive" :aria-label="disk.path" :aria-busy="locked">
        <header class="drive-head">
          <span class="tile" :class="{ info: disk.table_lock }"><AppIcon name="disk"/></span>
          <div class="drive-title">
            <h2>{{ disk.path }}</h2>
            <span v-if="disk.table" class="tag">{{ disk.table === 'dos' ? 'MBR' : disk.table.toUpperCase() }}</span>
            <span v-if="disk.table_lock" class="table-lock"><AppIcon name="lock"/>{{ disk.table_lock }}</span>
          </div>
          <p v-if="disk.model || disk.serial" class="sub">
            <span v-if="disk.model">{{ disk.model }}</span><span v-if="disk.serial">序列号 {{ disk.serial }}</span>
          </p>
          <strong class="drive-size">{{ formatBytes(disk.size_bytes) }}</strong>
          <button v-if="rows.length" class="icon-btn" :aria-expanded="!collapsed.has(disk.path)"
            :title="collapsed.has(disk.path) ? '展开分区' : '收起分区'" :aria-label="(collapsed.has(disk.path) ? '展开分区 ' : '收起分区 ') + disk.path"
            @click="collapsed.has(disk.path) ? collapsed.delete(disk.path) : collapsed.add(disk.path)">
            <AppIcon name="down"/>
          </button>
        </header>
        <template v-if="!collapsed.has(disk.path) && rows.length">
          <div class="disk-map" aria-hidden="true">
            <div v-for="row in rows" :key="row.volume?.path ?? row.start" :class="['segment', row.tone]"
              :style="{ flexGrow: row.size / disk.size_bytes }" :title="row.name + ' · ' + formatBytes(row.size)">
              <span>{{ row.name.replace('/dev/', '') }}<span> · {{ formatBytes(row.size) }}</span></span>
            </div>
          </div>
          <div class="tbl-wrap">
            <table class="rtable" :aria-label="disk.path + ' 分区与未分配空间'">
              <thead><tr><th>分区</th><th>容量</th><th>文件系统</th><th>挂载位置</th><th>操作</th></tr></thead>
              <tbody>
                <tr v-for="row in rows" :key="row.volume?.path ?? row.start" :class="row.tone">
                  <td>
                    <div class="part-name"><i aria-hidden="true"/><strong>{{ row.name }}</strong></div>
                    <span v-if="row.volume?.label" class="sub">{{ row.volume.label }}</span>
                    <span v-if="row.area && disk.free.length > 1" class="sub">起始位置 {{ formatBytes(row.start) }}</span>
                  </td>
                  <td data-label="容量">{{ formatBytes(row.size) }}</td>
                  <template v-if="row.volume">
                    <td data-label="文件系统">
                      <span v-if="row.volume.filesystem">{{ row.volume.filesystem === 'xfs' ? 'XFS' : row.volume.filesystem }}</span>
                      <span v-else-if="row.tone === 'empty'" class="tag warn">未格式化</span>
                      <span v-else class="muted">—</span>
                    </td>
                    <td data-label="挂载位置">
                      <div>
                        <template v-for="point in row.volume.mounts" :key="point">
                          <router-link v-if="point.startsWith('/')" class="mount-link" :title="'打开目录 ' + point" :to="{ path: '/server/files', query: { path: point } }">
                            <AppIcon name="folder"/><span class="mono">{{ point }}</span>
                          </router-link>
                          <span v-else>交换空间</span>
                        </template>
                        <span v-if="!row.volume.mounts.length" class="muted">{{ row.volume.filesystem ? '未挂载' : '—' }}</span>
                        <span v-if="row.volume.configured" class="sub">{{ row.volume.managed ? '开机自动挂载' : '已有挂载配置' }}</span>
                      </div>
                    </td>
                    <td>
                      <div v-if="row.volume.protection" class="protection"><AppIcon name="lock"/>{{ row.volume.protection }}</div>
                      <div v-else class="row-act">
                        <el-button v-if="row.volume.mounts.length && row.volume.actions.includes('unmount')" size="small" :disabled="locked || missing.includes('umount')" @click="open({ action: 'unmount', disk, volume: row.volume })">卸载</el-button>
                        <el-button v-else-if="row.volume.actions.includes('mount')" size="small" :disabled="locked || missing.includes('mount')" @click="open({ action: 'mount', disk, volume: row.volume })">挂载</el-button>
                        <el-button v-else-if="row.volume.actions.includes('format')" size="small" :disabled="locked || !diskFilesystems(row.volume.size_bytes, missing).length" @click="open({ action: 'format', disk, volume: row.volume })">格式化</el-button>
                        <RowMenu v-if="row.menu.length" :items="row.menu" :label="row.name + ' 的更多操作'" :disabled="locked"/>
                        <span v-if="!row.volume.actions.length" class="muted">仅可查看</span>
                      </div>
                    </td>
                  </template>
                  <template v-else>
                    <td colspan="2" class="free-hint">{{ disk.table ? '可用于新建分区' : '首次分区将创建 GPT 分区表' }}</td>
                    <td>
                      <div class="row-act">
                        <el-button size="small" type="primary" :disabled="locked || missing.includes('parted')" @click="open({ action: 'create', disk, area: row.area })"><AppIcon name="plus"/>新建分区</el-button>
                      </div>
                    </td>
                  </template>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
        <p v-else-if="!rows.length" class="no-rows muted">没有可管理的分区或未分配空间</p>
      </section>
    </div>
    <DiskActionDialog v-if="edit" :missing="missing" v-model:open="dialogOpen" :edit="edit" :submitting="submitting" :error="submitError" @submit="submit" @closed="edit = undefined"/>
  </div>
</template>

<style scoped>
.disks > :deep(.banner) { box-shadow: var(--shadow); }
.drive { --map-grey: color-mix(in srgb, var(--muted) 18%, transparent); }
.drive-head {
  display: grid; grid-template-columns: auto minmax(0,1fr) auto auto; align-items: center;
  column-gap: 12px; padding: 20px calc(var(--pad) - 8px) 20px var(--pad);
}
.drive-head .tile { grid-area: 1 / 1 / 3; }
.drive-title, .table-lock, .protection, .part-name, .mount-link { display: flex; align-items: center; gap: 7px; }
.drive-title { grid-area: 1 / 2; flex-wrap: wrap; gap: 5px 10px; overflow-wrap: anywhere; }
.drive-title h2 { font-family: var(--mono); font-size: 18px; }
.drive-head .sub { grid-area: 2 / 2; margin-top: 2px; display: flex; flex-wrap: wrap; column-gap: 12px; }
.drive-head .sub span + span::before { content: '·'; margin-right: 10px; }
.drive-size { grid-area: 1 / 3 / 3; font-size: 18px; letter-spacing: -.3px; }
.drive-head .icon-btn { grid-area: 1 / 4 / 3; }
.table-lock, .protection, .free-hint { color: var(--muted); font-size: 13px; }
.table-lock .icon, .protection .icon { width: 14px; height: 14px; }
.drive-head button[aria-expanded=true] .icon { transform: rotate(180deg); }
.protected { --color: var(--ram); --label: var(--blue); }
.mounted { --color: var(--cpu); --label: var(--accent); }
.ready { --color: var(--violet); --label: var(--violet); }
.empty { --color: var(--disk); --label: var(--el-color-warning); }
.free { --color: var(--muted); --label: var(--secondary); }
.disk-map { display: flex; height: 36px; margin: 0 var(--pad) 20px; background: var(--soft); border-radius: 8px; overflow: hidden; }
.segment {
  flex-basis: 0; min-width: 7px; display: grid; align-items: center; justify-items: center;
  background: color-mix(in srgb, var(--color) 15%, var(--surface)); color: var(--label);
  border-bottom: 3px solid var(--color); container-type: inline-size;
}
.segment + .segment { border-left: 3px solid var(--surface); }
.segment > span { font-size: 13px; white-space: nowrap; font-weight: 600; max-width: 100%; overflow: hidden; text-overflow: ellipsis; }
.segment > span > span { font-weight: 450; }
@container (max-width: 180px) { .segment > span > span { display: none; } }
@container (max-width: 58px) { .segment > span { display: none; } }
.segment.free, .free .part-name i {
  background: repeating-linear-gradient(125deg, transparent 0 5px, var(--map-grey) 5px 7px), var(--wash);
  border-bottom-color: var(--line);
}
.segment.free > span { background: var(--wash); padding-inline: 6px; border-radius: 5px; }
.part-name { gap: 10px; font: 14px/1.5 var(--mono); }
.free .part-name { font: inherit; }
.part-name i { display: inline-block; width: 11px; height: 11px; flex: none; border-radius: 3px; background: var(--color); }
.free .part-name i { border: 1px solid var(--muted); }
.part-name + .sub { margin-left: 21px; }
.mount-link { width: fit-content; max-width: 100%; }
.mount-link:hover span { text-decoration: underline; text-underline-offset: 3px; }
.mount-link .icon { width: 15px; }
.protection { justify-content: end; }
.no-rows { border-top: 1px solid var(--line); padding: 16px var(--pad); }
th:first-child { width: 24%; }
th:nth-child(2) { width: 15%; }
th:nth-child(3) { width: 16%; }
th:last-child { width: 178px; }
td { padding-block: 13px; height: 61px; }
@media (max-width: 980px) {
  td { height: auto; }
  .rtable tr { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: start; gap: 6px 10px; }
  .rtable tr td { padding: 0; margin: 0; }
  .rtable tr td:first-child { margin: 0; }
  .rtable td[data-label="容量"] { display: block; justify-self: end; font-weight: 550; }
  .rtable td[data-label="容量"]::before { display: none; }
  .rtable td:nth-child(n+3) { grid-column: 1/-1; }
  .rtable td .tag { justify-self: start; }
  .rtable tr .row-act { margin-top: 4px; }
  .protection { justify-content: start; }
  .disk-map { margin-bottom: var(--pad); }
  .tbl-wrap { border-top: 1px solid var(--line); }
}
@media (max-width: 820px) {
  .disks > :deep(.banner) { position: sticky; z-index: 3; top: calc(66px + env(safe-area-inset-top)); }
}
@media (max-width: 580px) {
  .disks :deep(.page-head) { position: relative; }
  .disks :deep(.page-head .actions) { position: absolute; top: -4px; right: 0; }
  .disks :deep(.page-head p) { margin-top: 12px; }
  .refresh-text { display: none; }
  .drive-head { padding-block: 12px; column-gap: 8px; }
  .drive-head .tile, .drive-size, .drive-head .icon-btn { grid-row: 1; }
  .drive-title { gap: 4px 7px; }
  .drive-title h2 { font-size: 16px; }
  .drive-size { font-size: 15px; }
  .drive-head .sub { margin: 5px 8px 0 0; font-size: 12px; grid-column: 1/-1; }
  .drive-head .sub span + span::before { display: none; }
  .tile { width: 32px; height: 32px; border-radius: 9px; }
  .table-lock { width: 100%; font-size: 12px; }
  .rtable .el-button { height: 44px; }
}
@media (max-width: 385px) {
  .drive-head .tile { display: none; }
  .drive-title { grid-column: 1/3; }
}
</style>
