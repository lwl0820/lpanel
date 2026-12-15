<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { ElAlert, ElButton, ElCheckbox, ElDialog, ElForm, ElFormItem, ElInput, ElOption, ElSelect } from 'element-plus'
import type { DiskEdit, DiskInput } from '../server-disks-api'
import { diskFilesystems, MiB, partitionSize } from '../server-disks'
import { formatBytes } from '../format'
import AppIcon from './AppIcon.vue'

const props = defineProps<{ edit: DiskEdit; missing: string[]; submitting: boolean; error: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ submit: [input: DiskInput]; closed: [] }>()
const selection = props.edit
const volume = selection.action === 'create' ? undefined : selection.volume
const available = selection.action === 'create' ? selection.area.size_mib : 0
const titles = {
  create: '新建分区', format: '格式化分区', delete: '删除分区', mount: '挂载',
  unmount: volume?.mounts.length ? '卸载' : '取消自动挂载',
}
const destructive = selection.action === 'format' || selection.action === 'delete'
const filesystems = diskFilesystems(volume?.size_bytes ?? 0, props.missing)
const form = reactive({
  all: true, size: '', unit: (available >= 1024 ? 'GiB' : 'MiB') as 'GiB' | 'MiB',
  filesystem: filesystems[0], confirmed: false,
  mountPoint: volume?.configured || '/mnt/' + volume?.path.split('/').pop(), autoMount: false,
})
const sizeMiB = computed(() => form.all ? available : partitionSize(form.size, form.unit))
const attempted = ref(false)
const validation = computed(() => {
  if (selection.action === 'create') {
    if (!sizeMiB.value) return '容量需为正数，且能换算为整数 MiB'
    if (sizeMiB.value > available) return '分区容量不能超过所选的未分配空间'
  }
  if (selection.action === 'mount' && !form.mountPoint.startsWith('/')) return '请填写以 / 开头的目录路径'
  return ''
})

function submit() {
  attempted.value = true
  if (props.submitting || validation.value || (destructive && !form.confirmed)) return
  if (selection.action === 'create') {
    emit('submit', { start_mib: selection.area.start_mib, size_mib: sizeMiB.value })
    return
  }
  const path = selection.volume.path
  switch (selection.action) {
    case 'format': emit('submit', { path, confirmed: form.confirmed, filesystem: form.filesystem }); break
    case 'delete': emit('submit', { path, confirmed: form.confirmed }); break
    case 'mount': emit('submit', { path, mount_point: form.mountPoint, auto_mount: form.autoMount }); break
    case 'unmount': emit('submit', { path }); break
  }
}
</script>

<template>
  <el-dialog v-model="open" :title="titles[selection.action]" width="min(510px, calc(100vw - 32px))" append-to-body
    :close-on-click-modal="false" :show-close="!submitting" :close-on-press-escape="!submitting" @closed="emit('closed')">
    <el-form id="disk-form" :model="form" :disabled="submitting" label-position="top" class="dialog-form" novalidate @submit.prevent="submit">
      <div class="target">
        <span class="tile"><AppIcon name="disk"/></span>
        <div>
          <strong class="mono">{{ volume?.path ?? selection.disk.path }}</strong>
          <p v-if="selection.action === 'create'" class="sub">未分配空间 · 从 {{ formatBytes(selection.area.start_mib * MiB) }} 开始</p>
          <p v-else class="sub">{{ [volume?.label, volume?.filesystem || '未格式化', volume?.mounts[0]].filter(Boolean).join(' · ') }}</p>
          <p v-if="destructive && selection.disk.serial" class="sub">磁盘序列号 {{ selection.disk.serial }}</p>
        </div>
        <strong>{{ formatBytes(volume?.size_bytes ?? available * MiB) }}</strong>
      </div>

      <template v-if="selection.action === 'create'">
        <div class="field">
          <label>分区容量</label>
          <div class="segments" role="group" aria-label="分区容量">
            <button type="button" :aria-pressed="form.all" @click="form.all = true">全部空间</button>
            <button type="button" :aria-pressed="!form.all" @click="form.all = false">自定义</button>
          </div>
        </div>
        <el-form-item v-if="!form.all" :error="attempted || form.size ? validation : ''">
          <div class="size-field">
            <el-input v-model="form.size" type="number" min="0" step="any" inputmode="decimal" aria-label="分区容量" placeholder="输入容量" aria-describedby="size-hint"/>
            <el-select v-model="form.unit" aria-label="容量单位">
              <el-option label="GiB" value="GiB"/><el-option label="MiB" value="MiB"/>
            </el-select>
          </div>
          <span id="size-hint" class="hint">最多 {{ available.toLocaleString() }} MiB，1 GiB 等于 1,024 MiB。</span>
        </el-form-item>
        <div v-if="!validation" class="preview">
          <div class="bar"><i :style="{ width: sizeMiB / available * 100 + '%' }"/></div>
          <span>新分区 <b>{{ formatBytes(sizeMiB * MiB) }}</b></span>
          <span v-if="sizeMiB < available">剩余 {{ formatBytes((available - sizeMiB) * MiB) }}</span>
        </div>
        <p class="hint">{{ selection.disk.table ? '' : '将先为这块磁盘创建 GPT 分区表。' }}创建后可单独格式化和挂载。</p>
      </template>

      <template v-if="selection.action === 'format'">
        <fieldset>
          <legend>文件系统</legend>
          <label v-for="fs in (['ext4', 'xfs'] as const)" :key="fs" :class="{ chosen: form.filesystem === fs }">
            <input v-model="form.filesystem" type="radio" name="filesystem" :value="fs" :disabled="!filesystems.includes(fs)"/>
            <span><strong>{{ fs === 'ext4' ? 'Ext4' : 'XFS' }}</strong>
              <span class="sub">{{ missing.includes(`mkfs.${fs}`) ? '未安装格式化工具' : fs === 'ext4' ? '常规文件存储' : filesystems.includes(fs) ? '适合大文件' : '至少需要 300 MiB' }}</span>
            </span>
          </label>
        </fieldset>
      </template>
      <template v-if="destructive">
        <p class="banner bad"><AppIcon name="alert"/><span class="txt">{{ selection.action === 'format'
          ? '格式化会清除该分区中的全部数据，无法撤销。'
          : '删除后，这段空间将变为未分配，原有文件将无法直接访问。删除分区不会安全擦除数据。' }}</span></p>
        <el-checkbox v-model="form.confirmed">已核对分区并备份重要数据</el-checkbox>
      </template>
      <template v-if="selection.action === 'mount'">
        <el-form-item label="挂载目录" for="disk-mount" :error="attempted ? validation : ''">
          <el-input id="disk-mount" v-model.trim="form.mountPoint" :readonly="!!volume?.configured" placeholder="/mnt/data" class="mono-input" aria-describedby="mount-hint"/>
          <span id="mount-hint" class="hint">{{ volume?.configured ? '使用已有挂载配置中的目录。' : '请选择空目录，目录不存在时将自动创建。' }}</span>
        </el-form-item>
        <el-checkbox v-if="!volume?.configured && volume?.uuid" v-model="form.autoMount">开机自动挂载</el-checkbox>
        <p v-if="!volume?.configured && !form.autoMount" class="hint">本次挂载将在服务器重启后失效。</p>
      </template>
      <template v-if="selection.action === 'unmount'">
        <p v-if="volume?.mounts.length">卸载后将无法从此目录访问分区中的文件，文件会保留。请先停止使用该目录的程序。</p>
        <p v-if="volume?.managed" class="hint">将取消 {{ volume.configured }} 的开机自动挂载。</p>
        <p v-else-if="volume?.configured" class="hint">已有的开机挂载配置会保留。</p>
      </template>
      <el-alert v-if="error" role="alert" :title="error" type="error" show-icon :closable="false"/>
    </el-form>
    <template #footer>
      <el-button :disabled="submitting" @click="open = false">取消</el-button>
      <el-button :type="destructive ? 'danger' : 'primary'" native-type="submit" form="disk-form" :loading="submitting"
        :disabled="destructive && !form.confirmed">{{ selection.action === 'create' ? '创建分区' : titles[selection.action] }}</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.target { display: flex; align-items: center; gap: 12px; background: var(--wash); padding: 14px; border-radius: 11px; margin-bottom: 20px; }
.target > div { min-width: 0; flex: 1; }
.target .mono { font-weight: 600; font-size: 15px; }
.target .sub, fieldset .sub { margin-top: 0; }
.target .tile { background: var(--surface); border: 1px solid var(--line); }
.field, .size-field, .preview { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.field { margin-bottom: 14px; }
.field label { margin: 0; }
.size-field { width: 100%; flex-wrap: nowrap; }
.size-field .el-select { max-width: 100px; }
.preview { font-size: 13px; color: var(--muted); margin: 16px 0; gap: 8px; }
.bar { width: 100%; height: 9px; border-radius: 6px; overflow: hidden; background: var(--soft); }
.bar i { display: block; height: 100%; background: var(--cpu); }
fieldset { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); padding: 0; margin: 0 0 18px; border: 0; gap: 10px; min-width: 0; }
legend { padding: 0; font-weight: 550; margin-bottom: 8px; color: var(--ink); }
fieldset label { display: flex; align-items: baseline; gap: 8px; min-width: 0; border: 1px solid var(--el-border-color); border-radius: 10px; padding: 12px; cursor: pointer; }
fieldset input { margin: 0; }
fieldset label:has(:disabled) { cursor: not-allowed; opacity: .65; }
.chosen { border-color: var(--accent); background: var(--selected); }
.banner { margin-bottom: 12px; align-items: baseline; }
@media (max-width: 450px) {
  .target .tile { display: none; }
  fieldset { grid-template-columns: 1fr; }
  fieldset .sub { display: inline; margin-left: 8px; }
}
</style>
