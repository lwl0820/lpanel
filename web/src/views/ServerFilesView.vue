<script setup lang="ts">
/* global ClipboardEvent, DragEvent, EventTarget, File */
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, shallowRef, useTemplateRef, watch } from 'vue'
import {
  ElAlert, ElButton, ElCheckbox, ElDialog, ElForm, ElFormItem,
  ElInput, ElPagination, ElProgress, ElMessage, type ButtonInstance,
} from 'element-plus'
import { layout } from '../theme'
import { useRoute, useRouter } from 'vue-router'
import { APIError } from '../api'
import { errorText, formatBytes, formatTime } from '../format'
import { entrySize, orderedEntries, selectionSize, type FileOrder } from '../server-files'
import { serverFiles, type ServerDirectory, type ServerFileEntry } from '../server-files-api'
import AppIcon from '../components/AppIcon.vue'
import ListState from '../components/ListState.vue'
import FilterField from '../components/FilterField.vue'
import PageHeader from '../components/PageHeader.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'
import RowMenu, { type MenuItem } from '../components/RowMenu.vue'

const route = useRoute()
const router = useRouter()
const { path } = route.query
const initialPath = typeof path === 'string' && path.startsWith('/') ? path : '/'
const directory = shallowRef<ServerDirectory>()
const pathDraft = ref<string>()
const pathInput = useTemplateRef('pathInput')
const currentCrumb = useTemplateRef('currentCrumb')
const loading = ref(false)
const loadError = ref('')
const saving = ref(false)
const uploading = ref(false)
const busy = computed(() => loading.value || saving.value || uploading.value)
const checkedPaths = ref(new Set<string>())
const checkedEntries = computed(() => matches.value.filter(entry => checkedPaths.value.has(entry.path)))
const checkedFolders = computed(() => checkedEntries.value.filter(entry => entry.kind === 'dir'))
const actionableEntries = computed(() => matches.value.filter(entry => entry.kind !== 'other'))
const clipboard = shallowRef<{ action: 'copy' | 'move'; entries: ServerFileEntry[] }>()
const clipboardOpen = ref(false)
const clipboardType = 'application/x-lpanel-server-files'
let clipboardMarker = ''
const batchResult = shallowRef<{ action: string; succeeded: number; failures: { path: string; reason: string }[] }>()
const fileInput = useTemplateRef('fileInput')
const filePanel = useTemplateRef('filePanel')
const tableRegion = useTemplateRef('tableRegion')
const page = ref(1)
const pageSize = 50
const entries = computed(() => directory.value?.entries ?? [])
const skippedNames = computed(() => directory.value?.skipped_names ?? 0)
const order = ref<FileOrder>('default')
const sizeOrders = {
  default: { arrow: '↕', aria: undefined, next: 'asc', title: '从小到大排序' },
  asc: { arrow: '↑', aria: 'ascending', next: 'desc', title: '从大到小排序' },
  desc: { arrow: '↓', aria: 'descending', next: 'default', title: '恢复默认顺序' },
} as const
const sizeOrder = computed(() => sizeOrders[order.value])
const sizes = reactive(new Map<string, number>())
const sizeAction = '计算大小'
const sizeProgress = ref('')
const query = ref('')
const matches = computed(() => {
  const name = query.value.trim().toLowerCase()
  return name ? entries.value.filter(entry => entry.name.toLowerCase().includes(name)) : entries.value
})
watch(query, () => {
  checkedPaths.value.clear()
  page.value = 1
  tableRegion.value?.scrollTo({ top: 0 })
})
const sortedEntries = computed(() => orderedEntries(matches.value, sizes, order.value))
const rows = computed(() => sortedEntries.value
  .slice((page.value - 1) * pageSize, page.value * pageSize)
  .map(entry => ({ entry, size: entrySize(entry, sizes) })))
const selectionSummary = computed(() => {
  const count = checkedEntries.value.length
  if (!count) return ''
  const { bytes, unknown } = selectionSize(checkedEntries.value, sizes)
  if (unknown === count) return `已选 ${count} 项 · 大小未知`
  if (unknown) return `已选 ${count} 项 · 已知大小 ${formatBytes(bytes)} · ${unknown} 项大小未知`
  return `已选 ${count} 项 · 合计 ${formatBytes(bytes)}`
})
const crumbs = computed(() => {
  const result = [{ name: '/', path: '/' }]
  for (const name of (directory.value?.path ?? initialPath).slice(1).split('/').filter(Boolean)) {
    result.push({ name, path: childPath(result[result.length - 1].path, name) })
  }
  return result
})
const parent = computed(() => crumbs.value.at(-2))
const kindLabels = { dir: '文件夹', file: '文件', link: '链接', other: '其他' }
const byteCount = new Intl.NumberFormat('zh-CN')

function sortBySize() {
  order.value = sizeOrder.value.next
  page.value = 1
  tableRegion.value?.scrollTo({ top: 0 })
}

function childPath(path: string, name: string) {
  return path === '/' ? `/${name}` : `${path}/${name}`
}

async function editPath() {
  pathDraft.value = directory.value?.path ?? initialPath
  await nextTick()
  pathInput.value?.focus()
  pathInput.value?.select()
}

async function cancelPath() {
  pathDraft.value = undefined
  if (directory.value) loadError.value = ''
  await nextTick()
  currentCrumb.value?.focus()
}

async function loadDirectory(path = directory.value?.path ?? initialPath) {
  if (loading.value) return
  loading.value = true
  loadError.value = ''
  try {
    const next = await serverFiles.list(path)
    const changed = next.path !== directory.value?.path
    if (changed) {
      query.value = ''
      page.value = 1
      order.value = 'default'
      checkedPaths.value.clear()
      tableRegion.value?.scrollTo(0, 0)
    } else {
      checkedPaths.value = new Set(next.entries.filter(entry => checkedPaths.value.has(entry.path)).map(entry => entry.path))
    }
    if (pathDraft.value !== undefined || (changed && filePanel.value?.contains(document.activeElement))) {
      void nextTick(() => filePanel.value?.focus({ preventScroll: true }))
    }
    pathDraft.value = undefined
    sizes.clear()
    if (batchResult.value?.action === sizeAction) batchResult.value = undefined
    directory.value = next
    if (layout.value === 'workbench' && changed && route.path === '/server/files') {
      void router.replace({ query: { path: next.path === '/' ? undefined : next.path } })
    }
    page.value = Math.min(page.value, Math.max(1, Math.ceil(matches.value.length / pageSize)))
  } catch (e) {
    loadError.value = errorText(e, '无法打开文件夹')
    pathInput.value?.focus()
  } finally {
    loading.value = false
  }
}
interface UploadItem {
  id: number
  path: string
  size: number
  received: number
  status: 'waiting' | 'uploading' | 'done' | 'failed'
  error?: string
}
const uploadItems = ref<UploadItem[]>([])
const pendingUploads: { item: UploadItem; file: File; directory: string }[] = []
let nextUpload = 0
let leaving = false

onMounted(() => {
  window.addEventListener('paste', pasteFiles)
  void loadDirectory()
})
onUnmounted(() => {
  window.removeEventListener('paste', pasteFiles)
  leaving = true
  pendingUploads.length = 0
})

function chooseFiles() {
  const input = fileInput.value
  if (!input) return
  const files = Array.from(input.files ?? [])
  input.value = ''
  enqueueUploads(files)
}

function allowFileDrop(event: DragEvent) {
  if (!event.dataTransfer?.types.includes('Files')) return
  event.preventDefault()
  event.dataTransfer.dropEffect = directory.value && !loading.value && !saving.value ? 'copy' : 'none'
}

function dropFiles(event: DragEvent) {
  const transfer = event.dataTransfer
  if (!transfer?.types.includes('Files')) return
  event.preventDefault()
  const items = Array.from(transfer.items).filter(item => item.kind === 'file')
  if (items.length === 0) {
    enqueueUploads(transfer.files)
    return
  }
  const files: File[] = []
  let hasDirectory = false
  for (const item of items) {
    if (item.webkitGetAsEntry?.()?.isDirectory) {
      hasDirectory = true
      continue
    }
    const file = item.getAsFile()
    if (file) files.push(file)
  }
  if (hasDirectory) ElMessage.warning('暂时只支持上传文件，请打开文件夹后选择里面的文件')
  enqueueUploads(files)
}

function isTextField(target: EventTarget | null) {
  return target instanceof window.HTMLElement
    && (target.isContentEditable || target.closest('input:not([type="checkbox"]), textarea, select'))
}

function pasteFiles(event: ClipboardEvent) {
  if (dialogOpen.value || event.defaultPrevented || loading.value || saving.value || !directory.value) return
  const target = event.target
  if (isTextField(target)) return
  const transfer = event.clipboardData
  if (!transfer) return
  if (transfer.files.length) {
    event.preventDefault()
    enqueueUploads(transfer.files)
    return
  }
  if (!window.getSelection()?.toString() && target instanceof window.Node && filePanel.value?.contains(target)
      && clipboard.value && clipboardMarker && transfer.getData(clipboardType) === clipboardMarker) {
    event.preventDefault()
    void pasteEntries()
  }
}

function copyOrCut(event: ClipboardEvent, action: 'copy' | 'move') {
  const target = event.target
  if (dialogOpen.value || event.defaultPrevented || busy.value || !checkedEntries.value.length || !event.clipboardData) return
  if (window.getSelection()?.toString() || isTextField(target)) return
  holdEntries(action, checkedEntries.value)
  clipboardMarker = String(Math.random())
  event.clipboardData.setData(clipboardType, clipboardMarker)
  event.preventDefault()
}

function enqueueUploads(files: Iterable<File>) {
  const current = directory.value?.path
  if (!current || loading.value || saving.value) return
  for (const file of files) {
    const item = reactive<UploadItem>({
      id: ++nextUpload,
      path: childPath(current, file.name),
      size: file.size,
      received: 0,
      status: 'waiting',
    })
    uploadItems.value.push(item)
    pendingUploads.push({ item, file, directory: current })
  }
  if (!uploading.value && pendingUploads.length) void processUploads()
}

async function processUploads() {
  uploading.value = true
  const changedDirectories = new Set<string>()
  try {
    for (let next = pendingUploads.shift(); next; next = pendingUploads.shift()) {
      const { item, file, directory: destination } = next
      let id: string | undefined
      item.status = 'uploading'
      try {
        const session = await serverFiles.createUpload(item.path, file.size)
        id = session.id
        while (!leaving && item.received < file.size) {
          const chunk = file.slice(item.received, item.received + session.chunk_size)
          const { received } = await serverFiles.uploadChunk(id, item.received, chunk)
          item.received = received
        }
        if (leaving) {
          await serverFiles.abortUpload(id).catch(() => {})
          return
        }
        await serverFiles.completeUpload(id)
        item.status = 'done'
        changedDirectories.add(destination)
      } catch (e) {
        item.error = e instanceof APIError && e.status === 413 ? '服务器拒绝了上传分片，分片大小超出限制' : errorText(e, '上传失败')
        item.status = 'failed'
        if (id) await serverFiles.abortUpload(id).catch(() => {})
      }
    }
  } finally {
    uploading.value = false
    if (!leaving && directory.value && changedDirectories.has(directory.value.path)) await loadDirectory()
  }
}

function holdEntries(action: 'copy' | 'move', entriesToHold: ServerFileEntry[]) {
  clipboard.value = { action, entries: entriesToHold }
  clipboardOpen.value = false
  clipboardMarker = ''
}

function retainClipboard(entries: ServerFileEntry[]) {
  if (clipboard.value && entries.length) {
    clipboard.value = { ...clipboard.value, entries }
  } else {
    clipboard.value = undefined
    clipboardMarker = ''
  }
  filePanel.value?.focus({ preventScroll: true })
}

async function runBatch(
  action: string,
  targets: ServerFileEntry[],
  perform: (entry: ServerFileEntry, index: number) => Promise<unknown>,
) {
  const failures: { path: string; reason: string }[] = []
  const succeeded = new Set<string>()
  for (const [index, entry] of targets.entries()) {
    try {
      await perform(entry, index)
      succeeded.add(entry.path)
    } catch (e) {
      failures.push({ path: entry.path, reason: errorText(e, `${action}失败`) })
    }
  }
  batchResult.value = { action, succeeded: succeeded.size, failures }
  return succeeded
}

async function calculateSizes(folders: ServerFileEntry[]) {
  saving.value = true
  batchResult.value = undefined
  try {
    await runBatch(sizeAction, folders, async (entry, index) => {
      sizeProgress.value = `正在计算 ${index + 1}/${folders.length}：${entry.name}`
      sizes.delete(entry.path)
      const { size } = await serverFiles.size(entry.path)
      sizes.set(entry.path, size)
    })
  } finally {
    sizeProgress.value = ''
    saving.value = false
  }
}

async function pasteEntries() {
  const transfer = clipboard.value
  const destination = directory.value?.path
  if (!transfer || !destination || busy.value) return
  saving.value = true
  try {
    const move = transfer.action === 'move'
    const succeeded = await runBatch(move ? '移动' : '复制', transfer.entries, entry => serverFiles[transfer.action](entry.path, destination))
    if (move) retainClipboard(transfer.entries.filter(entry => !succeeded.has(entry.path)))
    await loadDirectory()
  } finally {
    saving.value = false
  }
}

type FileAction = 'mkdir' | 'rename' | 'edit' | 'remove' | 'attributes' | 'compress' | 'extract'
const actions = {
  mkdir: { title: '新建文件夹', submit: '创建', done: '文件夹已创建' },
  rename: { title: '重命名', submit: '保存', done: '名称已修改' },
  edit: { title: '编辑文本', submit: '保存', done: '文件已保存' },
  remove: { title: '确认删除', submit: '删除', done: '已删除' },
  attributes: { title: '修改权限和所有者', submit: '保存', done: '已修改' },
  compress: { title: '压缩为 ZIP', submit: '压缩', done: 'ZIP 压缩包已创建' },
  extract: { title: '解压 ZIP', submit: '解压', done: 'ZIP 已解压' },
}
const target = shallowRef<{ action: FileAction; path: string; entries: ServerFileEntry[] }>()
const dialog = computed(() => target.value && actions[target.value.action])
const dialogOpen = ref(false)
const cancelButton = ref<ButtonInstance>()
const nameInput = useTemplateRef('nameInput')
const modeInput = useTemplateRef('modeInput')
const ownerInput = useTemplateRef('ownerInput')
const attributes = reactive({ applyMode: false, mode: '', applyOwner: false, owner: '', recursive: false })
const includesDirectory = computed(() => target.value?.entries.some(entry => entry.kind === 'dir'))
const modeMixed = computed(() => target.value?.entries.some(entry => entry.mode !== target.value?.entries[0]?.mode))
const ownerMixed = computed(() => target.value?.entries.some(entry => entry.owner !== target.value?.entries[0]?.owner))
const draft = ref('')
const dialogError = ref('')
const readingText = ref(false)
const textReady = ref(false)
const checkedZip = computed(() => checkedEntries.value.length === 1 && isZipFile(checkedEntries.value[0]) ? checkedEntries.value[0] : undefined)
const checkedHasLink = computed(() => checkedEntries.value.some(entry => entry.kind === 'link'))
const nameLabels: Partial<Record<FileAction, string>> = {
  mkdir: '文件夹名称',
  rename: '新名称',
  compress: '压缩包名称',
  extract: '目标文件夹路径',
}

function isZipFile(entry: ServerFileEntry) {
  return entry.kind === 'file' && /\.zip$/i.test(entry.name)
}

function openCompression(items: ServerFileEntry[]) {
  if (!directory.value || !items.length) return
  const random = Array.from(window.crypto.getRandomValues(new Uint32Array(2)), value => value.toString(16).padStart(8, '0')).join('')
  return openAction('compress', directory.value.path, `压缩包-${random}.zip`, items)
}

async function openAction(action: FileAction, path: string, name = '', items: ServerFileEntry[] = []) {
  const selection = { action, path, entries: items }
  target.value = selection
  draft.value = name
  dialogError.value = ''
  textReady.value = false
  readingText.value = action === 'edit'
  dialogOpen.value = true
  if (action !== 'edit') return

  try {
    const result = await serverFiles.text(path)
    if (target.value === selection) {
      draft.value = result.text
      textReady.value = true
    }
  } catch (e) {
    if (target.value === selection) dialogError.value = errorText(e, '无法读取文件')
  } finally {
    if (target.value === selection) readingText.value = false
  }
}

async function submit() {
  const selection = target.value
  if (!selection || saving.value) return
  const { action, path } = selection
  if (action === 'edit' && !textReady.value) return
  const name = action === 'compress' ? draft.value.trim() : draft.value
  if ((action === 'mkdir' || action === 'rename' || action === 'compress') && (!name || name === '.' || name === '..' || name.includes('/'))) {
    dialogError.value = '请输入名称，不能使用 /、. 或 .. 作为路径名称'
    nameInput.value?.focus()
    return
  }
  if (action === 'extract' && !draft.value.startsWith('/')) {
    dialogError.value = '请输入以 / 开头的目标文件夹路径'
    nameInput.value?.focus()
    return
  }
  if (action === 'attributes') {
    if (!attributes.applyMode && !attributes.applyOwner) {
      dialogError.value = '请至少勾选一项要设置的内容'
      return
    }
    if (attributes.applyMode && !/^[0-7]{3,4}$/.test(attributes.mode)) {
      dialogError.value = '请输入三位或四位权限数字（0 到 7）'
      modeInput.value?.focus()
      return
    }
    if (attributes.applyOwner && !attributes.owner.trim()) {
      dialogError.value = '请输入所有者的用户名'
      ownerInput.value?.focus()
      return
    }
  }
  saving.value = true
  dialogError.value = ''
  try {
    switch (action) {
      case 'mkdir': await serverFiles.mkdir(childPath(path, draft.value)); break
      case 'rename': await serverFiles.rename(path, draft.value); break
      case 'edit': await serverFiles.saveText(path, draft.value); break
      case 'compress':
        await serverFiles.compress(path, selection.entries.map(entry => entry.name), /\.zip$/i.test(name) ? name : `${name}.zip`)
        break
      case 'extract':
        await serverFiles.extract(path, draft.value)
        break
      case 'remove':
        await runBatch('删除', selection.entries, entry => serverFiles.remove(entry.path))
        break
      case 'attributes': {
        const mode = attributes.applyMode ? attributes.mode : undefined
        const owner = attributes.applyOwner ? attributes.owner.trim() : undefined
        const recursive = attributes.recursive
        await runBatch('修改', selection.entries, entry => serverFiles.attributes(entry.path, {
          mode,
          owner,
          recursive: recursive && entry.kind === 'dir' ? true : undefined,
        }))
        break
      }
    }
    dialogOpen.value = false
    if (action !== 'remove' && action !== 'attributes') ElMessage.success(actions[action].done)
    await loadDirectory()
  } catch (e) {
    dialogError.value = errorText(e, `${actions[action].submit}失败`)
  } finally {
    saving.value = false
  }
}

function openAttributes(items: ServerFileEntry[]) {
  const first = items[0]
  if (!first) return
  attributes.applyMode = false
  attributes.mode = items.every(entry => entry.mode === first.mode) ? first.mode : ''
  attributes.applyOwner = false
  attributes.owner = items.every(entry => entry.owner === first.owner) ? first.owner : ''
  attributes.recursive = false
  return openAction('attributes', items.length === 1 ? first.path : '', '', items)
}

function menu(entry: ServerFileEntry): MenuItem[] {
  if (entry.kind === 'other') return []
  const items: MenuItem[] = [
    { label: '重命名', icon: 'edit', onSelect: () => { void openAction('rename', entry.path, entry.name) } },
    { label: '复制', icon: 'copy', onSelect: () => holdEntries('copy', [entry]) },
    { label: '剪切', icon: 'cut', onSelect: () => holdEntries('move', [entry]) },
  ]
  if (entry.kind !== 'link') items.push({ label: '压缩为 ZIP', icon: 'archive', onSelect: () => { void openCompression([entry]) } })
  if (isZipFile(entry)) items.push({ label: '解压 ZIP', icon: 'folder', onSelect: () => { if (directory.value) void openAction('extract', entry.path, directory.value.path) } })
  items.push(
    { label: '修改权限和所有者', icon: 'settings', divided: true, onSelect: () => { void openAttributes([entry]) } },
    { label: '删除', icon: 'trash', danger: true, divided: true, onSelect: () => { void openAction('remove', entry.path, '', [entry]) } },
  )
  return items
}
</script>

<template>
  <div class="page">
    <PageHeader title="文件管理">
      <input ref="fileInput" type="file" multiple hidden @change="chooseFiles"/>
      <el-button aria-label="新建文件夹" :disabled="busy || !directory" @click="directory && openAction('mkdir', directory.path)"><AppIcon name="plus"/><span>新建<span class="wide-label">文件夹</span></span></el-button>
      <el-button type="primary" aria-label="上传文件" :disabled="loading || saving || !directory" @click="fileInput?.click()"><AppIcon name="upload"/><span>上传<span class="wide-label">文件</span></span></el-button>
    </PageHeader>
    <ToolInstallNotice feature="files" @installed="loadDirectory()"/>

    <div class="file-workspace">
      <nav v-if="directory" class="panel folders" aria-label="目录导航">
        <h2>目录</h2>
        <button v-for="crumb in crumbs" :key="crumb.path" :aria-current="crumb.path === directory.path ? 'location' : undefined"
          :disabled="busy" :title="crumb.path" @click="loadDirectory(crumb.path)">
          <AppIcon name="down"/><span>{{ crumb.name }}</span>
        </button>
        <button v-for="folder in entries.filter(e => e.kind === 'dir')" :key="folder.path" class="subfolder"
          :disabled="busy" :title="folder.path" @click="loadDirectory(folder.path)">
          <AppIcon name="folder"/><span>{{ folder.name }}</span>
        </button>
      </nav>
      <div ref="filePanel" class="panel list-panel file-panel" tabindex="-1" @copy="copyOrCut($event, 'copy')" @cut="copyOrCut($event, 'move')" @dragover="allowFileDrop" @drop="dropFiles">
        <div class="location">
          <form v-if="pathDraft !== undefined" @submit.prevent="!busy && loadDirectory(pathDraft)" @keydown.esc="!busy && cancelPath()">
            <el-input ref="pathInput" v-model="pathDraft" class="mono-input" aria-label="文件夹路径" placeholder="从 / 开始输入路径" :readonly="busy" autocapitalize="none" spellcheck="false" @input="directory && (loadError = '')"/>
            <el-button native-type="submit" type="primary" :disabled="busy">跳转</el-button>
            <el-button :disabled="busy" @click="cancelPath">取消</el-button>
          </form>
          <template v-else>
            <div class="path">
              <button class="icon-btn" :disabled="busy || !parent" aria-label="上一级" title="上一级" @click="parent && loadDirectory(parent.path)"><AppIcon name="up"/></button>
              <button class="icon-btn" :disabled="busy" aria-label="刷新" title="刷新" @click="loadDirectory()"><AppIcon name="refresh" :class="{ spin: loading }"/></button>
              <nav :key="directory?.path" aria-label="当前目录" class="crumbs" @click.self="!busy && editPath()">
                <div class="trail" @click.self="!busy && editPath()">
                  <template v-for="crumb in crumbs.slice(0,-1)" :key="crumb.path">
                    <button :disabled="busy" @click="loadDirectory(crumb.path)">{{ crumb.name }}</button>
                    <AppIcon name="chevron"/>
                  </template>
                  <button ref="currentCrumb" aria-current="location" title="点击编辑路径" :disabled="busy" @click="editPath">{{ crumbs[crumbs.length - 1].name }}</button>
                </div>
              </nav>
              <button class="icon-btn" :disabled="busy" aria-label="编辑路径" title="编辑路径" @click="editPath"><AppIcon name="edit"/></button>
            </div>
          </template>
        </div>
        <el-alert v-if="loadError && directory" :title="loadError" role="alert" type="error" :closable="false" show-icon/>
        <div v-if="directory" class="file-toolbar" :class="{ selected: checkedEntries.length }" role="group" aria-label="文件操作">
          <el-checkbox v-if="actionableEntries.length" :model-value="checkedEntries.length === actionableEntries.length"
            :indeterminate="checkedEntries.length > 0 && checkedEntries.length < actionableEntries.length"
            :disabled="busy" @change="checkedPaths = new Set($event ? actionableEntries.map(entry => entry.path) : [])">
            {{ query ? '全选匹配项' : '全选' }}
          </el-checkbox>
          <span v-if="selectionSummary" class="selected-count" role="status">{{ selectionSummary }}</span>
          <template v-else>
            <span class="muted">{{ matches.length }} 项</span>
            <span class="drop-hint">拖入文件或粘贴即可上传</span>
          </template>
          <FilterField v-model="query" placeholder="搜索当前目录"/>
          <div v-if="checkedEntries.length" class="actions">
            <el-button size="small" :disabled="busy" @click="holdEntries('copy',checkedEntries)"><AppIcon name="copy"/>复制</el-button>
            <el-button size="small" :disabled="busy" @click="holdEntries('move',checkedEntries)"><AppIcon name="cut"/>剪切</el-button>
            <el-button v-if="checkedFolders.length" size="small" :disabled="busy" @click="calculateSizes(checkedFolders)">计算文件夹大小</el-button>
            <el-button size="small" :disabled="busy || checkedHasLink" @click="openCompression(checkedEntries)">压缩</el-button>
            <el-button v-if="checkedZip" size="small" :disabled="busy" @click="openAction('extract',checkedZip.path,directory.path)">解压</el-button>
            <el-button size="small" :disabled="busy" @click="openAttributes(checkedEntries)">修改权限和所有者</el-button>
            <el-button size="small" type="danger" plain :disabled="busy" @click="openAction('remove',checkedEntries[0].path,'',checkedEntries)">删除</el-button>
            <span v-if="checkedHasLink" class="muted">取消勾选链接后可压缩。</span>
          </div>
        </div>
        <div v-if="clipboard" class="file-clipboard">
          <div class="file-toolbar">
            <button type="button" class="link" :aria-expanded="clipboardOpen" @click="clipboardOpen = !clipboardOpen">
              <AppIcon :name="clipboardOpen ? 'down' : 'chevron'"/>{{ clipboard.action === 'copy' ? '已复制' : '已剪切' }} {{ clipboard.entries.length }} 项
            </button>
            <el-button size="small" type="primary" :disabled="busy" @click="pasteEntries">粘贴到此处</el-button>
            <el-button v-if="clipboardOpen" size="small" text :disabled="busy" @click="retainClipboard([])">清空清单</el-button>
          </div>
          <ul v-if="clipboardOpen" aria-label="待粘贴清单">
            <li v-for="entry in clipboard.entries" :key="entry.path">
              <span class="file-path">{{ entry.path.slice(0, -entry.name.length) }}<strong>{{ entry.name }}</strong></span>
              <el-button size="small" :disabled="busy" @click="retainClipboard(clipboard.entries.filter(item => item.path !== entry.path))">移出清单</el-button>
            </li>
          </ul>
        </div>
        <p v-if="sizeProgress" class="file-size-progress file-path" role="status"><AppIcon class="spin" name="refresh"/>{{ sizeProgress }}</p>
        <el-alert v-if="batchResult" :type="batchResult.failures.length ? 'warning' : 'success'" :role="batchResult.failures.length ? 'alert' : 'status'" show-icon @close="batchResult = undefined">
          <template #title>
            {{ batchResult.action }}成功 {{ batchResult.succeeded }} 项<span v-if="batchResult.failures.length">，失败 {{ batchResult.failures.length }} 项</span>
          </template>
          <ul v-if="batchResult.failures.length" class="file-errors">
            <li v-for="failure in batchResult.failures" :key="failure.path"><span class="file-path">{{ failure.path }}</span>：{{ failure.reason }}</li>
          </ul>
        </el-alert>
        <div v-if="uploadItems.length" class="file-uploads" role="region" aria-label="上传进度">
          <div class="file-toolbar">
            <strong>上传进度</strong>
            <el-button v-if="!uploading" size="small" text @click="uploadItems = []">清除记录</el-button>
          </div>
          <ul>
            <li v-for="item in uploadItems" :key="item.id">
              <span class="file-path">{{ item.path }}</span>
              <span v-if="item.status === 'failed'" class="file-upload-error">{{ item.error }}</span>
              <span v-else-if="item.status === 'done'" role="status">已上传</span>
              <span v-else-if="item.status === 'waiting'">等待上传</span>
              <span v-else-if="item.received === item.size" role="status">正在保存</span>
              <el-progress v-else :percentage="Math.floor(item.received * 100 / item.size)" :aria-label="`上传 ${item.path}`"/>
            </li>
          </ul>
        </div>
        <el-alert v-if="skippedNames > 0" :title="`有 ${skippedNames} 项因名称编码无法显示。`" type="warning" :closable="false" show-icon/>
        <ListState :loading="!directory && !loadError" :error="directory ? '' : loadError" :empty="!matches.length" icon="folder" :title="query ? '没有匹配的文件或文件夹' : skippedNames > 0 ? '没有可显示的项目' : '文件夹为空'" @retry="loadDirectory()">
          <div ref="tableRegion" class="tbl-wrap file-table-region" tabindex="0" role="region" aria-label="文件列表" :aria-busy="loading">
            <table class="file-table" role="table">
              <caption class="sr">文件列表</caption>
              <thead role="rowgroup">
                <tr role="row">
                  <th role="columnheader" scope="col"><span class="sr">选择</span></th>
                  <th role="columnheader" scope="col" class="file-name-heading">名称</th>

                  <th role="columnheader" scope="col" class="file-size-heading" :aria-sort="sizeOrder.aria">
                    <button type="button" :disabled="busy" :title="sizeOrder.title" @click="sortBySize">
                      大小 <span aria-hidden="true">{{ sizeOrder.arrow }}</span>
                    </button>
                  </th>
                  <th role="columnheader" scope="col">权限</th>
                  <th role="columnheader" scope="col">所有者</th>
                  <th role="columnheader" scope="col">修改时间</th>
                  <th role="columnheader" scope="col">操作</th>
                </tr>
              </thead>
              <tbody role="rowgroup">
                <tr v-for="{ entry, size } in rows" :class="{ picked: checkedPaths.has(entry.path) }" :key="entry.path" role="row">
                  <td role="cell" class="file-checkbox">
                    <el-checkbox v-if="entry.kind !== 'other'" :model-value="checkedPaths.has(entry.path)" :aria-label="`选择 ${entry.name}`" :disabled="busy"
                      @change="$event ? checkedPaths.add(entry.path) : checkedPaths.delete(entry.path)"/>
                  </td>
                  <th role="rowheader" scope="row" class="file-name">
                    <div :class="'kind-' + entry.kind">
                      <span class="sr">{{ kindLabels[entry.kind] }}</span>
                      <AppIcon :title="kindLabels[entry.kind]" :name="entry.kind === 'dir' ? 'folder' : entry.kind === 'link' ? 'link' : isZipFile(entry) ? 'archive' : 'log'"/>
                      <button v-if="entry.kind === 'dir'" type="button" class="link" :disabled="busy" @click="loadDirectory(entry.path)">{{ entry.name }}</button>
                      <button v-else-if="entry.kind === 'file'" type="button" class="link" :disabled="busy" :title="'编辑 ' + entry.name" @click="openAction('edit', entry.path)">{{ entry.name }}</button>
                      <span v-else>{{ entry.name }}</span>
                    </div>
                  </th>

                  <td role="cell" class="num file-size">
                    <div class="file-size-content">
                      <details v-if="size !== undefined">
                        <summary>{{ formatBytes(size) }}<span class="sr">，查看精确字节数</span></summary>
                        {{ byteCount.format(size) }} 字节
                      </details>
                      <button v-if="entry.kind === 'dir'" type="button" class="icon-btn calculate" :disabled="busy"
                        :title="size === undefined ? '计算大小' : '重新计算大小'" :aria-label="`计算 ${entry.name} 的大小`"
                        @click="calculateSizes([entry])"><AppIcon name="refresh"/><span v-if="size === undefined">计算</span></button>
                      <span v-else-if="size === undefined">—</span>
                    </div>
                  </td>
                  <td role="cell" class="file-mode"><span class="file-attribute-label">权限 </span>{{ entry.mode || '—' }}</td>
                  <td role="cell" class="file-owner"><span class="file-attribute-label">所有者 </span>{{ entry.owner || '—' }}</td>
                  <td role="cell" class="num muted file-time">{{ formatTime(entry.modified_at) }}</td>
                  <td role="cell" class="file-actions">
                    <span v-if="entry.kind !== 'other'" class="row-act">
                      <button v-if="entry.kind === 'file'" type="button" class="icon-btn" title="编辑" :aria-label="`编辑 ${entry.name}`" :disabled="busy" @click="openAction('edit', entry.path)"><AppIcon name="edit"/></button>
                      <a v-if="entry.kind === 'file'" class="icon-btn" title="下载" :href="serverFiles.downloadURL(entry.path)" :aria-label="`下载 ${entry.name}`" download><AppIcon name="download"/></a>
                      <RowMenu :label="entry.name + ' 更多操作'" :items="menu(entry)" :disabled="busy"/>
                    </span>
                    <span v-else>—</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-if="matches.length > pageSize" class="panel-f file-pages">
            <span class="muted">共 {{ matches.length }} 项</span>
            <el-pagination v-model:current-page="page" :page-size="pageSize" :total="matches.length" :pager-count="5" :disabled="busy" size="small" layout="prev, pager, next" @current-change="tableRegion?.scrollTo({ top: 0 })"/>
          </div>
        </ListState>
      </div>
    </div>
  </div>

  <el-dialog
    v-model="dialogOpen" class="file-editor" :title="dialog?.title ?? ''" append-to-body align-center
    :width="target?.action === 'edit' ? 'min(920px, calc(100vw - 24px))' : 'min(520px, calc(100vw - 32px))'"
    :close-on-click-modal="false" :close-on-press-escape="!saving" :show-close="!saving"
    @opened="target?.action === 'remove' ? cancelButton?.ref?.focus() : nameInput?.focus()"
  >
    <el-alert v-if="dialogError" :title="dialogError" role="alert" type="error" :closable="false" show-icon/>
    <template v-if="target?.action === 'remove'">
      <p>确定永久删除 <code v-if="target.entries.length === 1" class="file-path">{{ target.path }}</code><template v-else>选中的 {{ target.entries.length }} 项</template>？</p>
      <p v-if="includesDirectory">选中文件夹中的所有文件和子文件夹也会永久删除。</p>
    </template>
    <template v-else-if="target?.action === 'edit'">
      <p class="file-path mono">{{ target.path }}</p>
      <p v-if="readingText" class="state" role="status">正在读取文件…</p>
      <el-input v-if="textReady" v-model="draft" class="mono-input" type="textarea" :rows="12" :disabled="saving" aria-label="文件内容" spellcheck="false"/>
    </template>
    <el-form v-else label-position="top" @submit.prevent="submit">
      <template v-if="target?.action === 'attributes'">
        <p v-if="target.path" class="file-path mono">{{ target.path }}</p>
        <p v-else>已选 {{ target.entries.length }} 项</p>
        <el-checkbox v-model="attributes.applyMode" :disabled="saving" @change="dialogError = ''">设置权限</el-checkbox>
        <el-form-item label="权限（如 0644）">
          <el-input ref="modeInput" v-model="attributes.mode" name="mode" inputmode="numeric" :placeholder="modeMixed ? '所选项目的权限不同' : undefined"
            :disabled="saving || !attributes.applyMode" @input="dialogError = ''"/>
        </el-form-item>
        <el-checkbox v-model="attributes.applyOwner" :disabled="saving" @change="dialogError = ''">设置所有者</el-checkbox>
        <el-form-item label="所有者（服务器用户名）">
          <el-input ref="ownerInput" v-model="attributes.owner" name="owner" autocapitalize="none" spellcheck="false" :placeholder="ownerMixed ? '所选项目的所有者不同' : undefined"
            :disabled="saving || !attributes.applyOwner" @input="dialogError = ''"/>
        </el-form-item>
        <el-checkbox v-if="includesDirectory" v-model="attributes.recursive" :disabled="saving">同时应用到子文件和子文件夹</el-checkbox>
      </template>
      <template v-else-if="target">
        <p v-if="target.action === 'compress'">将 {{ target.entries.length }} 项压缩到当前文件夹。</p>
        <p v-else-if="target.action === 'extract'" class="file-path mono">{{ target.path }}</p>
        <el-form-item :label="nameLabels[target.action]">
          <el-input ref="nameInput" v-model="draft" :name="target.action" :disabled="saving" @input="dialogError = ''"/>
        </el-form-item>
      </template>
    </el-form>
    <template #footer>
      <el-button ref="cancelButton" :disabled="saving" @click="dialogOpen = false">取消</el-button>
      <el-button :type="target?.action === 'remove' ? 'danger' : 'primary'" :loading="saving" :disabled="target?.action === 'edit' && !textReady" @click="submit">{{ dialog?.submit }}</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.file-workspace { flex: 1; min-height: 0; display: flex; gap: var(--gap); }
.file-panel { outline-offset: 4px; flex: 1; overflow: auto; }
.folders { flex: 0 0 clamp(170px,15vw,260px); overflow: auto; padding: 12px 8px; }
.folders h2 { padding: 0 8px 10px; }
.folders button { width: 100%; text-align: left; display: flex; align-items: center; gap: 8px; border-radius: 6px; padding: 8px; }
.folders button:hover { background: var(--wash); }
.folders button[aria-current] { color: var(--accent); background: var(--tint); font-weight: 600; }
.folders span { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.folders .subfolder { padding-left: 20px; }
@media(max-width:1180px) { .folders { display: none; } }
.location, .path, .location form, .crumbs, .file-toolbar, .file-name div, .file-size-content, .file-size-progress {
  display: flex; gap: 10px; align-items: center; min-width: 0;
}
.location { padding: 16px var(--pad); flex-wrap: wrap; gap: 12px 18px; }
.location form { width: 100%; }
.path { gap: 4px; flex: 1 1 280px; }
/* 由右侧开始滚动，窗口变窄时当前目录仍在视野内。 */
.crumbs { flex: 1; flex-direction: row-reverse; margin-left: 8px; padding: 0 8px; overflow-x: auto; background: var(--wash); border: 1px solid var(--line); border-radius: 9px; cursor: text; scrollbar-width: thin; }
.trail { display: flex; align-items: center; flex: none; gap: 2px; min-width: 100%; }
.crumbs .icon { width: 14px; color: var(--muted); }
.crumbs button { min-height: 36px; padding: 0 7px; white-space: nowrap; flex: none; font: 14px var(--mono); }
.crumbs button[aria-current] { font-weight: 600; cursor: text; }
.crumbs button:hover { color: var(--accent); background: var(--tint); }
.file-toolbar { padding: 10px var(--pad); gap: 14px; border-top: 1px solid var(--line); flex-wrap: wrap; font-size: 13px; }
.file-toolbar.selected, .file-clipboard { background: var(--tint); }
.drop-hint { color: var(--muted); }
.file-toolbar .query-field { margin-left: auto; }
.file-toolbar .actions { width: 100%; }
.file-clipboard .file-toolbar { justify-content: flex-start; }
.file-clipboard ul, .file-uploads ul { list-style: none; padding: 0 var(--pad) 12px; max-height: 240px; overflow: auto; margin: 0; }
.file-clipboard li, .file-uploads li { display: flex; gap: 10px; flex-wrap: wrap; padding: 6px 0; align-items: center; }
.file-clipboard li .file-path, .file-uploads li .file-path { flex: 1 1 180px; }
.file-uploads .el-progress { width: min(220px,100%); }
.file-upload-error { color: var(--red); }
.file-path, .file-errors, .file-uploads { overflow-wrap: anywhere; white-space: pre-wrap; }
.file-size-progress { padding: 12px var(--pad); color: var(--accent); }
.file-table { table-layout: fixed; }
thead th { position: sticky; z-index: 2; top: 0; padding-inline: 8px; }
thead th:first-child { width: 48px; }
thead th:nth-child(3) { width: 155px; }
thead th:nth-child(4) { width: 70px; }
thead th:nth-child(5) { width: 14%; }
thead th:nth-child(6) { width: 158px; }
thead th:last-child { width: 146px; text-align: right; padding-right: var(--pad); }
tbody td, .file-name { padding: 7px 8px; font-size: 13px; }
tbody .file-checkbox { padding-left: var(--pad); }
.file-name { border-top: 1px solid var(--el-border-color-lighter); background: inherit; text-align: left; font-size: 14px; font-weight: 500; color: var(--ink); }
.file-name div { white-space: pre-wrap; }
.file-name .link { text-align: left; color: inherit; display: block; overflow-wrap: anywhere; min-height: 32px; }
.file-name .link:hover { color: var(--accent); }
.file-name .icon { width: 21px; height: 21px; color: var(--muted); }
.kind-dir .icon { fill: #ffdc93; color: #d3952e; stroke-width: 1.4; }
.kind-link .icon { color: var(--blue); }
.file-attribute-label { display: none; }
.file-size-content { gap: 4px; }
.file-size-content summary { cursor: pointer; }
.file-size-heading button { font-weight: 600; }
.file-size-heading button:hover, .file-size-content summary:hover, .file-size-heading[aria-sort] button { color: var(--accent); }
.file-size-content .calculate { width: auto; padding-inline: 6px; font-size: 12px; }
.file-size-content .icon { width: 15px; height: 15px; }
.file-actions { text-align: right; }
.row-act { flex-wrap: nowrap; gap: 2px; }
tbody tr:hover .file-name { background: var(--wash); }
tbody tr.picked :is(td,th) { background: var(--selected); }
.file-editor .file-path { background: var(--wash); padding: 10px; border-radius: 9px; }
.file-editor :is(p,.el-alert) { margin-bottom: 14px; }
.file-editor .el-form-item { margin-block: 6px 14px; }
.file-editor .mono-input :deep(textarea) { height: min(48vh,580px); font-size: 14px; tab-size: 4; }
@media(max-width:1080px) {
  .file-table, tbody, thead { display: block; }
  thead { position: sticky; z-index: 2; top: 0; }
  thead tr { display: flex; justify-content: space-between; background: var(--wash); align-items: center; padding-inline: var(--pad); }
  thead th { padding: 9px 0; width: auto !important; }
  thead th:not(.file-name-heading,.file-size-heading) { position: absolute; clip-path: inset(50%); width: 1px !important; overflow: hidden; padding: 0; }
  tbody tr {
    display: grid; grid-template-columns: 28px minmax(0,1fr) auto; align-items: center;
    grid-template-areas: "check name buttons" ". time size" ". mode owner";
    border-top: 1px solid var(--line); padding: 10px var(--pad); gap: 4px;
  }
  tbody tr.picked { background: var(--selected); }
  tbody tr :is(th,td) { padding: 0; border: none; }
  .file-name { border: none; }
  tbody tr td:first-child, tbody tr td:last-child { padding: 0; }
  .file-checkbox { grid-area: check; }
  .file-name { grid-area: name; }
  .file-size { grid-area: size; }
  .file-actions { grid-area: buttons; }
  .file-time { grid-area: time; }
  .file-owner { grid-area: owner; max-width: 38vw; }
  .file-mode { grid-area: mode; }
  .file-mode, .file-owner, .file-time { font-size: 12px; color: var(--muted); }
  .file-attribute-label { display: inline; }
  .file-size-content, .row-act { justify-content: flex-end; }
  .file-owner { text-align: right; }
  .file-toolbar .actions { margin-left: 0; }
}
@media(max-width:620px) {
  .wide-label, .drop-hint, .file-actions button[title="编辑"] { display: none; }
  .location { padding: 8px; }
  .path { gap: 0; }
  .crumbs { margin-left: 2px; padding: 0 3px; }
  .crumbs button { padding-inline: 5px; }
  .file-toolbar { gap: 5px 9px; padding: 8px 12px; }
  .file-toolbar .query-field { width: auto; flex: 1 1 126px; max-width: 220px; padding-inline: 8px; }
  .file-toolbar .query-field input { font-size: 14px; height: 36px; }
  .selected-count { order: 1; width: 100%; }
  .selected .actions { order: 2; }
  .file-table tbody tr {
    grid-template-columns: 24px minmax(90px,1fr) minmax(0,1fr) auto;
    grid-template-areas: "check name name buttons" ". mode owner owner" ". size time time";
    gap: 0 4px; padding: 5px 10px 7px;
  }
  .file-size-content { justify-content: flex-start; flex-wrap: wrap; gap: 0; }
  .file-size-content .calculate { padding: 0; height: 32px; }
  .file-mode, .file-time, .file-owner { line-height: 1.7; }
  .file-owner { max-width: none; }
  .file-time { text-align: right; }
  .file-size { min-height: 32px; display: flex; align-items: center; }
  .file-name .link { min-height: 40px; }
  .file-actions .icon-btn { color: var(--accent); }
  .file-name div { gap: 7px; }
  .file-name :is(span,button) { min-width: 0; }
  .file-pages { justify-content: center; padding-inline: 8px; }
}
</style>
